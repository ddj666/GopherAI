// Package markdown shares the upload parser's heading rules with evidence readers.
package markdown

import "strings"

type Context struct {
	Path         [6]string
	Fence        string
	Continuation bool
}

func Heading(line string) (int, string, bool) {
	level := len(line) - len(strings.TrimLeft(line, "#"))
	if level < 1 || level > 6 || level >= len(line) || !strings.ContainsRune(" \t", rune(line[level])) {
		return 0, "", false
	}
	title := []rune(strings.TrimSpace(line[level:]))
	return level, string(title[:min(len(title), 160)]), true
}

// Scan consumes one logical line. A split line cannot introduce another heading.
func (c *Context) Scan(line string) bool {
	if c.Continuation {
		c.Continuation = false
		return false
	}
	line = strings.TrimSpace(line)
	if c.Fence != "" {
		if strings.HasPrefix(line, c.Fence) {
			c.Fence = ""
		}
		return false
	}
	if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
		c.Fence = line[:3]
		return false
	}
	level, title, ok := Heading(line)
	if ok {
		c.Path[level-1] = title
		clear(c.Path[level:])
	}
	return ok
}
func (c Context) Current() string {
	for i := len(c.Path) - 1; i >= 0; i-- {
		if c.Path[i] != "" {
			return c.Path[i]
		}
	}
	return ""
}
