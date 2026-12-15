package memory

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// 快照版本与问答记录里的版本取值一致：-1 尚未建立，0 历史数据，1 按记忆编号的旧格式，
// 2 带逻辑编号的当前格式。未知版本不解析也不注入。
const (
	SnapshotPending = -1
	SnapshotLegacy  = 1
	SnapshotGroups  = 2
)

var (
	ErrSnapshotVersion = errors.New("unsupported memory snapshot version")
	ErrSnapshotCorrupt = errors.New("memory snapshot is corrupt")
)

// SnapshotItem 是一条实际注入模型的结构化记忆。
// MemoryGroupID 是事项的逻辑编号，自动更新生成新记录后仍能据它判断旧事项是否已被用户删除。
type SnapshotItem struct {
	MemoryID        uint   `json:"memoryId"`
	MemoryGroupID   string `json:"memoryGroupId,omitempty"`
	Key             string `json:"key"`
	Kind            string `json:"kind"`
	Content         string `json:"content"`
	SourceMessageID uint   `json:"sourceMessageId,omitempty"`
	DocumentIDs     []uint `json:"documentIds,omitempty"`
}

// Snapshot 记录一轮问答实际注入模型的记忆，用于重新生成时还原。
type Snapshot struct {
	Version int            `json:"version"`
	Items   []SnapshotItem `json:"items"`
}

// Encode 序列化快照；没有事项时也写入空列表，明确表示该轮没有注入结构化记忆。
func (s Snapshot) Encode() string {
	if s.Items == nil {
		s.Items = []SnapshotItem{}
	}
	if s.Version == 0 {
		s.Version = SnapshotGroups
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return ""
	}
	return string(raw)
}

// DecodeSnapshot 按问答记录里的版本解析快照。
// present 为 false 表示这一轮没有可还原的快照：历史数据（0）或尚未建立的快照（-1）。
// 版本不受支持、记录版本与 JSON 版本不一致或内容损坏时返回错误，调用方不再注入记忆。
func DecodeSnapshot(raw string, version int) (Snapshot, bool, error) {
	switch version {
	case 0, SnapshotPending:
		return Snapshot{}, false, nil
	case SnapshotLegacy, SnapshotGroups:
	default:
		return Snapshot{}, false, fmt.Errorf("%w: %d", ErrSnapshotVersion, version)
	}
	var snapshot Snapshot
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &snapshot); err != nil {
		return Snapshot{}, false, fmt.Errorf("%w: %v", ErrSnapshotCorrupt, err)
	}
	if snapshot.Version != version {
		return Snapshot{}, false, fmt.Errorf("%w: record=%d json=%d", ErrSnapshotVersion, version, snapshot.Version)
	}
	return snapshot, true, nil
}

// SnapshotFilter 判断一条快照事项是否在清理时移除。
type SnapshotFilter func(groupID string, memoryID uint) bool

// FilterSnapshot 从已保存的快照里移除满足条件的事项，保留其余条目、顺序和未识别的字段。
// changed 为 false 表示这一轮快照没有涉及目标事项，不需要写回；未知版本原样保留。
func FilterSnapshot(raw string, drop SnapshotFilter) (string, bool, error) {
	snapshot, err := parseSnapshot(raw)
	if err != nil {
		return "", false, err
	}
	if snapshot.version != SnapshotLegacy && snapshot.version != SnapshotGroups {
		return "", false, nil
	}
	kept := make([]json.RawMessage, 0, len(snapshot.items))
	changed := false
	for _, item := range snapshot.items {
		var header struct {
			MemoryGroupID string `json:"memoryGroupId"`
			MemoryID      uint   `json:"memoryId"`
		}
		if err := json.Unmarshal(item, &header); err != nil {
			return "", false, fmt.Errorf("%w: %v", ErrSnapshotCorrupt, err)
		}
		// 旧格式只有记忆编号，当前格式按逻辑编号识别；两者由调用方分别判断。
		if drop(header.MemoryGroupID, header.MemoryID) {
			changed = true
			continue
		}
		kept = append(kept, item)
	}
	if !changed {
		return "", false, nil
	}
	snapshot.items = kept
	encoded, err := snapshot.encode()
	if err != nil {
		return "", false, err
	}
	return encoded, true, nil
}

// RemapSnapshotGroups 按映射改写当前格式快照里的逻辑编号，保留其余字段和顺序。
// 修复历史编号后必须同步改写快照，否则历史问答仍然指向旧编号。
func RemapSnapshotGroups(raw string, remap map[string]string) (string, bool, error) {
	if len(remap) == 0 {
		return "", false, nil
	}
	snapshot, err := parseSnapshot(raw)
	if err != nil {
		return "", false, err
	}
	if snapshot.version != SnapshotGroups {
		return "", false, nil
	}
	changed := false
	for i, item := range snapshot.items {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(item, &fields); err != nil {
			return "", false, fmt.Errorf("%w: %v", ErrSnapshotCorrupt, err)
		}
		value, ok := fields["memoryGroupId"]
		if !ok {
			continue
		}
		var group string
		if err := json.Unmarshal(value, &group); err != nil {
			return "", false, fmt.Errorf("%w: %v", ErrSnapshotCorrupt, err)
		}
		target, ok := remap[group]
		if !ok {
			continue
		}
		encoded, err := json.Marshal(target)
		if err != nil {
			return "", false, err
		}
		fields["memoryGroupId"] = encoded
		updated, err := json.Marshal(fields)
		if err != nil {
			return "", false, err
		}
		snapshot.items[i] = updated
		changed = true
	}
	if !changed {
		return "", false, nil
	}
	encoded, err := snapshot.encode()
	if err != nil {
		return "", false, err
	}
	return encoded, true, nil
}

// rawSnapshot 保留快照的原始内容，清理和改写只动需要修改的部分，
// 避免已有数据里的扩展字段在往返编解码中丢失。
type rawSnapshot struct {
	fields  map[string]json.RawMessage
	items   []json.RawMessage
	version int
}

func parseSnapshot(raw string) (rawSnapshot, error) {
	var snapshot rawSnapshot
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &snapshot.fields); err != nil {
		return rawSnapshot{}, fmt.Errorf("%w: %v", ErrSnapshotCorrupt, err)
	}
	if snapshot.fields == nil {
		return rawSnapshot{}, fmt.Errorf("%w: empty object", ErrSnapshotCorrupt)
	}
	if version, ok := snapshot.fields["version"]; ok {
		if err := json.Unmarshal(version, &snapshot.version); err != nil {
			return rawSnapshot{}, fmt.Errorf("%w: %v", ErrSnapshotCorrupt, err)
		}
	}
	if items, ok := snapshot.fields["items"]; ok {
		if err := json.Unmarshal(items, &snapshot.items); err != nil {
			return rawSnapshot{}, fmt.Errorf("%w: %v", ErrSnapshotCorrupt, err)
		}
	}
	return snapshot, nil
}

func (s rawSnapshot) encode() (string, error) {
	items := s.items
	if items == nil {
		items = []json.RawMessage{}
	}
	encoded, err := json.Marshal(items)
	if err != nil {
		return "", err
	}
	s.fields["items"] = encoded
	out, err := json.Marshal(s.fields)
	if err != nil {
		return "", err
	}
	return string(out), nil
}
