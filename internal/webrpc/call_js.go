package webrpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"syscall/js"
)

func request(op string, in any) ([]byte, error) {
	return json.Marshal(struct {
		Op   string
		Data any
	}{op, in})
}

func unpack(response []byte, out any) error {
	var reply Reply
	if err := json.Unmarshal(response, &reply); err != nil {
		return err
	}
	if reply.Error != nil {
		return reply.Error
	}
	if out != nil {
		return json.Unmarshal(reply.Data, out)
	}
	return nil
}

// Call is used by synchronous editor commands against the loopback companion.
// Background polling and cloud traffic use Async so they never hold the input loop.
func Call(op string, in, out any) (err error) {
	defer func() {
		if exc := recover(); exc != nil {
			err = fmt.Errorf("workspace unavailable: %v", exc)
		}
	}()
	b, err := request(op, in)
	if err != nil {
		return err
	}
	req := js.Global().Get("XMLHttpRequest").New()
	req.Call("open", "POST", "rpc", false)
	req.Call("setRequestHeader", "Content-Type", "application/json")
	req.Call("send", string(b))
	if req.Get("status").Int() != 200 {
		return errors.New("workspace unavailable: " + req.Get("statusText").String())
	}
	return unpack([]byte(req.Get("responseText").String()), out)
}

func Async(ctx context.Context, op string, in, out any) error {
	b, err := request(op, in)
	if err != nil {
		return err
	}
	url := js.Global().Get("URL").New("rpc", js.Global().Get("document").Get("baseURI")).Get("href").String()
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("workspace unavailable: %s", res.Status)
	}
	var reply Reply
	if err := json.NewDecoder(res.Body).Decode(&reply); err != nil {
		return err
	}
	if reply.Error != nil {
		return reply.Error
	}
	if out != nil {
		return json.Unmarshal(reply.Data, out)
	}
	return nil
}

// Keepalive queues the same authenticated same-origin operation during page dismissal.
func Keepalive(op string, in any) (queued bool) {
	defer func() {
		if recover() != nil {
			queued = false
		}
	}()
	b, err := request(op, in)
	if err != nil {
		return false
	}
	body := js.Global().Get("Blob").New([]any{string(b)}, map[string]any{"type": "application/json"})
	return js.Global().Get("navigator").Call("sendBeacon", "rpc", body).Bool()
}
