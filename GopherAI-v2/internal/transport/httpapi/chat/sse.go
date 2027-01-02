package chat

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"GopherAI/common/metrics"

	"github.com/gin-gonic/gin"
)

var errFlush = errors.New("SSE flush failed")

func writeAutoEvent(c *gin.Context, event string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	frame := make([]byte, 0, len(data)+len(event)+16)
	frame = append(frame, "event: "...)
	frame = append(frame, event...)
	frame = append(frame, "\ndata: "...)
	frame = append(frame, data...)
	frame = append(frame, '\n', '\n')
	n, err := c.Writer.Write(frame)
	if err != nil {
		return err
	}
	if n != len(frame) {
		return io.ErrShortWrite
	}
	if f, ok := c.Writer.(interface{ FlushError() error }); ok {
		if e := f.FlushError(); e != nil {
			return errors.Join(errFlush, e)
		}
		return nil
	}
	c.Writer.Flush()
	return nil
}

// Once a frame is incomplete, appending another one could turn a broken
// stream into a misleading completion. The saved result is still queryable.
type eventStream struct {
	c        *gin.Context
	meter    *metrics.Chat
	count    int
	err      error
	delivery metrics.Delivery
}

func (s *eventStream) write(event string, value any) error {
	if s.err != nil {
		return s.err
	}
	terminal := event == "done" || event == "error" || event == "stopped"
	if s.delivery.TerminalMS != nil {
		return io.ErrClosedPipe
	}
	if s.c.Request != nil && s.c.Request.Context().Err() != nil {
		s.err = s.c.Request.Context().Err()
		s.delivery.State = "cancelled"
		return s.err
	}
	var start time.Time
	if terminal {
		start = time.Now()
		s.delivery.Event = event
	}
	s.err = writeAutoEvent(s.c, event, value)
	if terminal {
		elapsed := time.Since(start).Milliseconds()
		s.delivery.TerminalMS = &elapsed
		s.delivery.State = "written"
	} else {
		s.delivery.State = "streaming"
	}
	if s.err != nil {
		s.delivery.State = "failed"
		switch {
		case errors.Is(s.err, errFlush):
			s.delivery.Failure = "flush_error"
		case errors.Is(s.err, io.ErrShortWrite):
			s.delivery.Failure = "short_write"
		default:
			s.delivery.Failure = "write_error"
		}
	}
	return s.err
}

func (s *eventStream) delta(text string) error {
	if err := s.write("delta", gin.H{"content": text, "sequence": s.count + 1}); err != nil {
		return err
	}
	s.count++
	if strings.TrimSpace(text) != "" {
		s.meter.FirstText()
	}
	return nil
}
