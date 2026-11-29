package gate

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"
)

type cdpMessage struct {
	ID      int             `json:"id,omitempty"`
	Session string          `json:"sessionId,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Code int `json:"code"`
	} `json:"error,omitempty"`
}

type cdp struct {
	conn    net.Conn
	closed  chan struct{}
	mu      sync.Mutex
	writeMu sync.Mutex
	next    int
	waiting map[int]chan cdpMessage
}

func openCDP(conn net.Conn, event func(cdpMessage)) *cdp {
	c := &cdp{conn: conn, closed: make(chan struct{}), waiting: map[int]chan cdpMessage{}}
	go func() {
		defer close(c.closed)
		scan := bufio.NewScanner(conn)
		scan.Buffer(make([]byte, 32<<10), 32<<20)
		scan.Split(func(data []byte, eof bool) (advance int, token []byte, err error) {
			for i, b := range data {
				if b == 0 {
					return i + 1, data[:i], nil
				}
			}
			if eof && len(data) != 0 {
				return 0, nil, errors.New("partial CDP message")
			}
			return 0, nil, nil
		})
		for scan.Scan() {
			var m cdpMessage
			if json.Unmarshal(scan.Bytes(), &m) != nil {
				return
			}
			if m.ID == 0 {
				event(m)
				continue
			}
			c.mu.Lock()
			waiting := c.waiting[m.ID]
			c.mu.Unlock()
			if waiting != nil {
				waiting <- m
			}
		}
	}()
	return c
}

type reply struct {
	id       int
	method   string
	response <-chan cdpMessage
}

func (c *cdp) forget(id int) {
	c.mu.Lock()
	delete(c.waiting, id)
	c.mu.Unlock()
}

func (c *cdp) send(ctx context.Context, session, method string, params any) (reply, error) {
	data, err := json.Marshal(params)
	if err != nil {
		return reply{}, err
	}
	response := make(chan cdpMessage, 1)
	c.mu.Lock()
	c.next++
	id := c.next
	c.waiting[id] = response
	c.mu.Unlock()
	msg := cdpMessage{ID: id, Session: session, Method: method}
	if params != nil {
		msg.Params = data
	}
	data, err = json.Marshal(msg)
	if err != nil {
		c.forget(id)
		return reply{}, err
	}
	c.writeMu.Lock()
	deadline, _ := ctx.Deadline()
	if deadline.IsZero() {
		deadline = time.Now().Add(10 * time.Second)
	}
	c.conn.SetWriteDeadline(deadline)
	_, err = c.conn.Write(append(data, 0))
	c.writeMu.Unlock()
	if err != nil {
		c.forget(id)
		return reply{}, fmt.Errorf("%s: CDP write failed", method)
	}
	return reply{id, method, response}, nil
}

func (c *cdp) receive(ctx context.Context, r reply, result any) error {
	defer c.forget(r.id)
	select {
	case <-ctx.Done():
		return fmt.Errorf("%s: %w", r.method, ctx.Err())
	case <-c.closed:
		return fmt.Errorf("%s: Chromium CDP closed", r.method)
	case m := <-r.response:
		if m.Error != nil {
			return fmt.Errorf("%s: Chromium CDP error %d", r.method, m.Error.Code)
		}
		if result != nil {
			return json.Unmarshal(m.Result, result)
		}
		return nil
	}
}

func (c *cdp) call(ctx context.Context, session, method string, params any, result any) error {
	pending, err := c.send(ctx, session, method, params)
	if err != nil {
		return err
	}
	return c.receive(ctx, pending, result)
}
