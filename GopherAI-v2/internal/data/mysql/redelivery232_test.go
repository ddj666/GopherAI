package mysql

import (
	"GopherAI/internal/application/externalmessage"
	"GopherAI/internal/domain/external"
	"GopherAI/model"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/streadway/amqp"
	"net"
	"os"
	"testing"
)

// Drop the first consumer after the actual InnoDB commit and before its ACK.
func TestV232CommitBeforeAck(t *testing.T) {
	host := os.Getenv("GOPHERAI_TEST_AMQP_HOST")
	if host == "" {
		t.Skip("isolated RabbitMQ not configured")
	}
	db := openTestDB(t)
	ctx := t.Context()
	f := newTestSession(t, db)
	s := NewChatStore(db)
	t.Cleanup(func() {
		db.Where("user_name=?", f.owner).Delete(&model.ExternalMessageReceipt{})
		db.Where("session_id=?", f.session).Delete(&model.Message{})
	})
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	broker := func() (*amqp.Connection, *amqp.Channel) {
		c, e := amqp.Dial("amqp://" + net.JoinHostPort(host, "5672"))
		must(e)
		ch, e := c.Channel()
		must(e)
		return c, ch
	}
	admin, ch := broker()
	defer admin.Close()
	q, e := ch.QueueDeclare("gopherai.redelivery."+uuid.NewString(), true, false, false, false, nil)
	must(e)
	defer ch.QueueDelete(q.Name, false, false, false)
	payload, e := json.Marshal(external.Message{SessionID: f.session, UserName: f.owner, Content: "delivery", IsUser: true})
	must(e)
	must(ch.Confirm(false))
	confirmation := ch.NotifyPublish(make(chan amqp.Confirmation, 1))
	must(ch.Publish("", q.Name, true, false, amqp.Publishing{MessageId: uuid.NewString(), Body: payload}))
	select {
	case m := <-confirmation:
		if !m.Ack {
			t.Fatal("publish")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	consumer := externalmessage.New(s, nil)
	for i := 0; i < 2; i++ {
		conn, reader := broker()
		m, ok, e := reader.Get(q.Name, false)
		must(e)
		if !ok || m.Redelivered != (i == 1) {
			t.Fatal("wrong delivery", i)
		}
		r, e := consumer.Consume(ctx, m.MessageId, m.Body)
		must(e)
		if r.Duplicate != (i == 1) {
			t.Fatal("receipt", i)
		}
		if i == 1 {
			must(m.Ack(false))
		}
		must(conn.Close())
	}
	p, e := s.SavedHistory(ctx, f.owner, f.session, nil, nil)
	must(e)
	if p.Total != 1 {
		t.Fatal("duplicate", p.Total)
	}
}
