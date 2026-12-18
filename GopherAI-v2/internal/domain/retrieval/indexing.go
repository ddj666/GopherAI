package retrieval

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
)

var ErrStale = errors.New("vector job no longer owns this revision")

type Spec struct {
	Version, Model string
	Dimension      int
}

func Hash(text string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(text))) }

// Input v1 is shared by indexing and verification. Never alter the citation text.
func Input(name, heading, body string) string {
	prefix := "文件名：" + name
	if heading != "" && !strings.HasPrefix(strings.TrimLeft(body, "# \t\r\n"), heading) {
		prefix += "\n章节：" + heading
	}
	return prefix + "\n\n" + body
}

type StoredRevision struct {
	UserID int64
	Revision
}
