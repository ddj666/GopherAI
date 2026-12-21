package evaluation

import (
	"GopherAI/common/metrics"
	"GopherAI/common/mysql"
	"GopherAI/config"
	"GopherAI/internal/app"
	chatapp "GopherAI/internal/application/chat"
	mysqlstore "GopherAI/internal/data/mysql"
	"GopherAI/internal/domain/memory"
	"GopherAI/model"
	"GopherAI/utils/myjwt"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"gorm.io/gorm"
)

type Database struct {
	Name, Host, User string
	Port             int
}

var evalDatabase = regexp.MustCompile(`^gopherai_eval_[a-z0-9_]{1,40}$`)

// Run uses a private router, a temporary image directory and an explicitly named evaluation database.
func Run(ctx context.Context, database Database, cases []Case) (Report, error) {
	return run(ctx, database, cases, nil)
}

func run(ctx context.Context, database Database, cases []Case, plan *Performance) (Report, error) {
	if !evalDatabase.MatchString(database.Name) {
		return Report{}, fmt.Errorf("验收数据库名必须以 gopherai_eval_ 开头")
	}
	if err := config.InitConfig(); err != nil {
		return Report{}, err
	}
	conf := config.GetConfig()
	conf.MysqlDatabaseName = database.Name
	if database.Host != "" {
		conf.MysqlHost = database.Host
	}
	if database.Port != 0 {
		conf.MysqlPort = database.Port
	}
	if database.User != "" {
		conf.MysqlUser = database.User
		conf.MysqlPassword = os.Getenv("GOPHERAI_EVAL_DB_PASSWORD")
	}
	conf.Key = uuid.NewString() + uuid.NewString()
	conf.ExpireDuration = 24

	gin.SetMode(gin.ReleaseMode)
	gin.DefaultWriter = io.Discard
	databaseHandle, err := mysql.OpenMigrated()
	if databaseHandle != nil {
		pool, poolErr := databaseHandle.DB()
		if poolErr != nil {
			return Report{}, poolErr
		}
		defer pool.Close()
	}
	if err != nil {
		return Report{}, err
	}
	dir, err := os.MkdirTemp("", "gopherai-ai-eval-")
	if err != nil {
		return Report{}, err
	}
	defer os.RemoveAll(dir)
	if err := os.Setenv("CHAT_IMAGE_DIR", dir); err != nil {
		return Report{}, err
	}

	var handler http.Handler
	var closeHandler func()
	hybrid := os.Getenv("GOPHERAI_EVAL_HYBRID") == "1"
	if hybrid {
		handler, closeHandler, err = app.NewEvaluationHandler(ctx, databaseHandle, conf.RAG)
		if err != nil {
			return Report{}, err
		}
	} else {
		handler, closeHandler = app.NewHTTPHandler(databaseHandle)
	}
	defer closeHandler()
	r := runner{waitIndex: hybrid, app: handler, db: databaseHandle}
	weather := r.weather()
	defer weather.Close()
	if err := os.Setenv("MCP_WEATHER_URL", weather.URL); err != nil {
		return Report{}, err
	}

	report := Report{Performance: plan, GeneratedAt: time.Now().UTC()}
	for _, test := range cases {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		if plan != nil {
			if err := r.measure(ctx, test, &report); err != nil {
				return report, err
			}
		} else {
			report.add(r.runCase(ctx, test))
		}
	}
	if len(cases) > 0 && cases[0].Suite == "agent" && cases[0].Agent != nil {
		report.Agent = agentBaseline(report.Results)
	}
	return report, nil
}

type runner struct {
	waitIndex      bool
	db             *gorm.DB
	app            http.Handler
	account        string
	token          string
	fault          *toolFault
	weatherMu      sync.Mutex
	beijingFixture bool
	cities         []string
}

func (r *runner) weather() *httptest.Server {
	mcpServer := server.NewMCPServer("evaluation-weather", "1")
	mcpServer.AddTool(mcp.NewTool("get_weather", mcp.WithString("city", mcp.Required())),
		func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			city, err := request.RequireString("city")
			if err != nil {
				return mcp.NewToolResultError("缺少城市"), nil
			}
			r.weatherMu.Lock()
			r.cities = append(r.cities, city)
			fault := r.fault
			beijing := r.beijingFixture
			r.weatherMu.Unlock()
			if err := fault.invoke(ctx, city); err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			switch city {
			case "杭州":
				return mcp.NewToolResultText("城市: Hangzhou\n温度: 17.0°C\n天气: 小雨\n湿度: 76%\n风速: 13.0 km/h"), nil
			case "北京":
				if beijing {
					return mcp.NewToolResultText("城市: Beijing\n温度: 12.0°C\n天气: 晴\n湿度: 45%\n风速: 8.0 km/h"), nil
				}
				return mcp.NewToolResultError("没有这个城市的固定天气"), nil
			case "南京":
				if fault != nil {
					return mcp.NewToolResultText("城市: Nanjing\n温度: 20.0°C\n天气: 多云\n湿度: 61%\n风速: 9.0 km/h"), nil
				}
				return mcp.NewToolResultError("没有这个城市的固定天气"), nil
			case "上海":
				return mcp.NewToolResultText("城市: Shanghai\n温度: 24.0°C\n天气: 晴\n湿度: 52%\n风速: 8.0 km/h"), nil
			default:
				return mcp.NewToolResultError("没有这个城市的固定天气"), nil
			}
		})
	return httptest.NewServer(server.NewStreamableHTTPServer(mcpServer, server.WithStateLess(true)))
}

func (r *runner) runCase(ctx context.Context, test Case) Result {
	result := Result{Case: test}
	r.account = "ai-eval-" + uuid.NewString()
	user := model.User{Username: r.account, Name: "AI evaluation"}
	if err := r.db.WithContext(ctx).Create(&user).Error; err != nil {
		result.ExecutionError = err.Error()
		return result
	}
	var err error
	r.token, err = myjwt.GenerateToken(user.ID, r.account)
	if err != nil {
		result.ExecutionError = err.Error()
		return result
	}
	saved, err := r.execute(ctx, test, &result)
	result.Answer = saved
	if err != nil {
		result.ExecutionError = err.Error()
	}
	return result
}

func (r *runner) execute(ctx context.Context, test Case, result *Result) (chatapp.AutoResult, error) {
	req := chatapp.AutoRequest{ExecutionID: uuid.NewString(), ModelType: "auto", RequestID: uuid.NewString(), Question: test.Question}
	if test.Setup == "restricted" {
		if _, err := r.document(ctx, "报名须知.txt"); err != nil {
			return chatapp.AutoResult{}, err
		}
	}
	if test.Scope {
		if _, err := r.document(ctx, "活动变更通知.md"); err != nil {
			return chatapp.AutoResult{}, err
		}
	}
	if len(test.Documents) > 0 {
		req.DocumentScope = &mysqlstore.DocumentScopeRequest{Mode: "selected"}
		for _, name := range test.Documents {
			id, err := r.document(ctx, name)
			if err != nil {
				return chatapp.AutoResult{}, err
			}
			req.DocumentScope.DocumentIDs = append(req.DocumentScope.DocumentIDs, id)
		}
	}
	var err error
	switch test.Setup {
	case "retry":
		err = r.retryFixture(ctx, &req)
	case "old", "updated", "expand", "frontend", "topics", "short", "deleted", "database":
		req.SessionID, err = r.seedHistory(ctx, test.Setup)
		if err == nil && test.Setup == "deleted" {
			err = r.deletedPreference(ctx, req.SessionID)
		}
	case "image", "follow":
		req.ImageID, err = r.uploadImage(ctx)
		if err == nil && test.Setup == "follow" {
			seed := chatapp.AutoRequest{ModelType: "auto", RequestID: uuid.NewString(), Question: "概括这张图片。", ImageID: req.ImageID}
			var saved chatapp.AutoResult
			saved, err = r.send(ctx, seed, false)
			if err == nil {
				req.SessionID, req.ImageID = saved.SessionID, ""
			}
		}
	}
	if err != nil {
		return chatapp.AutoResult{}, err
	}
	if test.Agent != nil && req.SessionID != "" && req.DocumentScope != nil {
		if _, err := mysqlstore.NewChatStore(r.db).SaveDocumentScope(ctx, r.account, req.SessionID, *req.DocumentScope); err != nil {
			return chatapp.AutoResult{}, err
		}
		req.DocumentScope = nil
	}
	r.weatherMu.Lock()
	r.cities = nil
	r.beijingFixture = test.ID == "PL29-J"
	r.fault = nil
	if test.Agent != nil {
		r.fault = &toolFault{spec: test.Agent.Fault}
	}
	r.weatherMu.Unlock()
	observed := metrics.ObserveChat(ctx, func(values map[string]any) { result.Metrics = values })
	if test.Suite == "performance" || test.Agent != nil {
		var cancel context.CancelFunc
		observed, cancel = context.WithTimeout(observed, 2*time.Minute)
		defer cancel()
	}
	saved, err := r.send(observed, req, test.Stream)
	if test.Suite == "planning" && err == nil {
		var row model.ChatTurn
		err = r.db.WithContext(ctx).Where("user_name=? AND request_id=?", r.account, req.RequestID).Take(&row).Error
		if err == nil {
			persisted := r.request(ctx, http.MethodGet, "/AI/chat/requests/"+req.RequestID, "", nil)
			var read chatapp.AutoResult
			left, _ := json.Marshal(saved.TaskPlan)
			right, _ := json.Marshal(row.TaskPlan)
			if json.Unmarshal(persisted.Body.Bytes(), &read) != nil || read.Content != saved.Content || read.RequestID != req.RequestID || read.ExecutionID != req.ExecutionID || row.ExecutionID != req.ExecutionID || row.ExecutionMetrics == nil || row.Status != model.ChatCompleted || !bytes.Equal(left, right) {
				err = fmt.Errorf("planning snapshot mismatch")
			} else {
				plan, _ := json.Marshal(read.TaskPlan)
				if !bytes.Equal(plan, right) {
					err = fmt.Errorf("request snapshot mismatch")
				}
				result.Metrics["execution"] = json.RawMessage(*row.ExecutionMetrics)
			}
		}
	}
	result.TimedOut = observed.Err() == context.DeadlineExceeded
	if result.TimedOut && err == nil {
		err = context.DeadlineExceeded
	}
	r.weatherMu.Lock()
	result.WeatherCities = slices.Clone(r.cities)
	r.weatherMu.Unlock()
	if err == nil && test.Setup == "deleted" {
		var turn model.ChatTurn
		err = r.db.WithContext(ctx).Select("memory_snapshot", "memory_snapshot_version").Where("request_id = ? AND user_name = ?", req.RequestID, r.account).Take(&turn).Error
		if err == nil {
			snapshot, ok, decodeErr := memory.DecodeSnapshot(turn.MemorySnapshot, turn.MemorySnapshotVersion)
			if decodeErr != nil || !ok || len(snapshot.Items) != 0 {
				result.Failures = append(result.Failures, "删除偏好后未得到空记忆快照")
			}
		}
	}
	return saved, err
}

func (r *runner) document(ctx context.Context, name string) (string, error) {
	data, err := dataset.ReadFile("fixtures/" + name)
	if err != nil {
		return "", err
	}
	var out struct{ Document struct{ ID string } }
	if err := r.upload(ctx, "/file/documents", "file", name, data, &out); err != nil {
		return "", err
	}
	if out.Document.ID == "" {
		return "", fmt.Errorf("验收资料缺少编号")
	}
	if r.waitIndex {
		if err := r.waitReady(ctx, out.Document.ID); err != nil {
			return "", err
		}
	}
	return out.Document.ID, nil
}

func (r *runner) waitReady(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("等待评测索引: %w", ctx.Err())
		case <-tick.C:
			resp := r.request(ctx, http.MethodGet, "/file/documents/"+id, "", nil)
			var out struct {
				Document struct {
					ID    string
					Index struct{ Status string }
				}
			}
			if resp.Code != http.StatusOK || json.Unmarshal(resp.Body.Bytes(), &out) != nil || out.Document.ID != id {
				return fmt.Errorf("评测索引状态无效 HTTP %d", resp.Code)
			}
			switch out.Document.Index.Status {
			case "ready":
				return nil
			case "pending", "processing":
			default:
				return fmt.Errorf("评测索引不可用: %s", out.Document.Index.Status)
			}
		}
	}
}

func (r *runner) send(ctx context.Context, payload chatapp.AutoRequest, stream bool) (chatapp.AutoResult, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return chatapp.AutoResult{}, err
	}
	path := "/AI/chat/auto"
	if stream {
		path += "/stream"
	}
	response := r.request(ctx, http.MethodPost, path, "application/json", data)
	var saved chatapp.AutoResult
	if stream && response.Code == http.StatusOK && !strings.HasPrefix(response.Header().Get("Content-Type"), "text/event-stream") {
		return saved, fmt.Errorf("流式请求未返回 SSE")
	}
	if !stream || !strings.HasPrefix(response.Header().Get("Content-Type"), "text/event-stream") {
		_ = json.Unmarshal(response.Body.Bytes(), &saved)
	} else {
		persisted := r.request(ctx, http.MethodGet, "/AI/chat/requests/"+payload.RequestID, "", nil)
		_ = json.Unmarshal(persisted.Body.Bytes(), &saved)
		if strings.Contains(response.Body.String(), "event: plan") {
			fmt.Printf("plan_event request=%s updates=%d\n", payload.RequestID, strings.Count(response.Body.String(), "event: task_update"))
		}
		if !strings.Contains(response.Body.String(), "\nevent: done\n") && saved.Status == model.ChatCompleted {
			return saved, fmt.Errorf("流式缺少完成事件")
		}
		if saved.Status == model.ChatCompleted {
			var text strings.Builder
			for _, event := range strings.Split(response.Body.String(), "\n\n") {
				data, ok := strings.CutPrefix(event, "event: delta\ndata: ")
				if !ok {
					continue
				}
				var delta struct{ Content string }
				if json.Unmarshal([]byte(data), &delta) != nil {
					return saved, fmt.Errorf("流式正文事件无效")
				}
				text.WriteString(delta.Content)
			}
			if text.String() != saved.Content {
				return saved, fmt.Errorf("流式正文与保存结果不一致")
			}
		}
	}
	if response.Code != http.StatusOK || saved.RequestID != payload.RequestID || saved.Status != model.ChatCompleted {
		return saved, fmt.Errorf("聊天 HTTP %d，状态 %s。%s", response.Code, saved.Status, saved.Error)
	}
	if strings.TrimSpace(saved.Content) == "" {
		return saved, fmt.Errorf("最终回答为空")
	}
	return saved, nil
}

func (r *runner) upload(ctx context.Context, path, field, filename string, data []byte, output any) error {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile(field, filename)
	if err != nil {
		return err
	}
	if _, err := part.Write(data); err != nil {
		return err
	}
	if err := form.Close(); err != nil {
		return err
	}
	reply := r.request(ctx, http.MethodPost, path, form.FormDataContentType(), body.Bytes())
	if reply.Code != http.StatusOK && reply.Code != http.StatusCreated {
		return fmt.Errorf("%s 上传 HTTP %d", path, reply.Code)
	}
	return json.Unmarshal(reply.Body.Bytes(), output)
}

func (r *runner) request(ctx context.Context, method, path, contentType string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(ctx, method, "/api/v1"+path, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+r.token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res := httptest.NewRecorder()
	r.app.ServeHTTP(res, req)
	return res
}
