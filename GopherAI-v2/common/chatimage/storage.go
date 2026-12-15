package chatimage

import (
	"GopherAI/model"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"image"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	"gorm.io/gorm"
)

const MaxBytes = 5 << 20

const (
	// 进模型上下文前，文件超过 compressThresholdBytes 或长边超过 maxModelImageEdge 时，
	// 先缩放并重编码成 JPEG。原图仍然按原样存储和展示，只有发给模型的那一份被压缩。
	// 编码是确定性的，同一张图每次得到的字节相同，前缀缓存不受影响。
	compressThresholdBytes = 1 << 20
	maxModelImageEdge      = 1568
	modelImageJPEGQuality  = 85
)

var ErrInvalidImage = errors.New("invalid chat image")

func Save(ctx context.Context, db *gorm.DB, owner string, source io.Reader) (model.ChatImage, error) {
	data, err := io.ReadAll(io.LimitReader(source, MaxBytes+1))
	if err != nil {
		return model.ChatImage{}, err
	}
	if len(data) > MaxBytes {
		return model.ChatImage{}, ErrInvalidImage
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 1 || config.Height < 1 || config.Width > 8192 || config.Height > 8192 {
		return model.ChatImage{}, ErrInvalidImage
	}
	switch format {
	case "jpeg", "png", "webp":
	default:
		return model.ChatImage{}, ErrInvalidImage
	}

	record := model.ChatImage{
		ID: uuid.NewString(), UserName: owner, Status: pending,
		ExpiresAt:       time.Now().UTC().Add(24 * time.Hour),
		ImageDimensions: model.ImageDimensions{ImageWidth: config.Width, ImageHeight: config.Height},
	}
	path, err := imagePath(owner, record.ID)
	if err != nil {
		return model.ChatImage{}, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return model.ChatImage{}, err
	}
	if err := db.WithContext(ctx).Create(&record).Error; err != nil {
		return model.ChatImage{}, err
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		_ = os.Remove(path)
		return model.ChatImage{}, err
	}
	return record, nil
}

func Open(owner, id string) (*os.File, string, error) {
	path, err := imagePath(owner, id)
	if err != nil {
		return nil, "", err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	header := make([]byte, 512)
	read, err := io.ReadFull(file, header)
	if err != nil && err != io.ErrUnexpectedEOF {
		_ = file.Close()
		return nil, "", err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		_ = file.Close()
		return nil, "", err
	}
	return file, http.DetectContentType(header[:read]), nil
}

func DataURL(owner, id string) (string, error) {
	path, err := imagePath(owner, id)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(path); err != nil {
		return "", err
	}
	// 缩放副本与 UUID 一一对应，原图不会原地替换；有副本就直接复用，
	// 避免每轮对话都重新解码一次大图。
	cachedPath := path + ".model.jpg"
	if cached, err := os.ReadFile(cachedPath); err == nil && len(cached) > 0 {
		return jpegDataURL(cached), nil
	}

	file, mime, err := Open(owner, id)
	if err != nil {
		return "", err
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, MaxBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > MaxBytes {
		return "", ErrInvalidImage
	}
	if encoded, ok := shrinkForModel(data); ok {
		// 写副本失败不影响本次请求，下次会再算一次。
		writeModelImage(cachedPath, encoded)
		return jpegDataURL(encoded), nil
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

func jpegDataURL(data []byte) string {
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(data)
}

// writeModelImage 原子写入缩放副本，权限与上传原图一致。
func writeModelImage(path string, data []byte) {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".model-*.tmp")
	if err != nil {
		return
	}
	name := tmp.Name()
	_, writeErr := tmp.Write(data)
	closeErr := tmp.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(name)
		return
	}
	if err := os.Chmod(name, 0600); err != nil {
		_ = os.Remove(name)
		return
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
	}
}

// shrinkForModel 在图片过大时缩放并重编码，返回是否做了处理。
// 带透明通道的 PNG / WebP 重编码成 JPEG 后会丢掉透明部分，这是有意的取舍。
func shrinkForModel(data []byte) ([]byte, bool) {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}
	if len(data) <= compressThresholdBytes && config.Width <= maxModelImageEdge && config.Height <= maxModelImageEdge {
		return nil, false
	}
	source, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}
	bounds := source.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	longest := width
	if height > longest {
		longest = height
	}
	if longest > maxModelImageEdge {
		scale := float64(maxModelImageEdge) / float64(longest)
		width = int(float64(width) * scale)
		height = int(float64(height) * scale)
	}
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	target := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.CatmullRom.Scale(target, target.Bounds(), source, bounds, draw.Src, nil)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, target, &jpeg.Options{Quality: modelImageJPEGQuality}); err != nil {
		return nil, false
	}
	return out.Bytes(), true
}

func imagePath(owner, id string) (string, error) {
	parsed, err := uuid.Parse(id)
	if owner == "" || err != nil || parsed.String() != id {
		return "", os.ErrNotExist
	}
	root := os.Getenv("CHAT_IMAGE_DIR")
	if root == "" {
		root = filepath.Join("uploads", "chat-images")
	}
	sum := sha256.Sum256([]byte(owner))
	return filepath.Join(root, hex.EncodeToString(sum[:]), id), nil
}
