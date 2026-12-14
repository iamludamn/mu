package render

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

// Chromium's debugging pipe uses NUL-delimited JSON. Send one request at a
// time and ignore asynchronous target events. Bound replies before decoding.
func evaluate(read io.Reader, write io.Writer, bundle []byte, input Input) (*Output, error) {
	messages := bufio.NewScanner(read)
	messages.Buffer(nil, 10<<20)
	messages.Split(func(b []byte, eof bool) (int, []byte, error) {
		if i := bytes.IndexByte(b, 0); i >= 0 {
			return i + 1, b[:i], nil
		}
		return 0, nil, nil
	})
	var session string
	id := 0
	call := func(method string, params any, result any) error {
		id++
		request := map[string]any{"method": method, "id": id, "params": params}
		if session != "" {
			request["sessionId"] = session
		}
		raw, err := json.Marshal(request)
		if err != nil {
			return err
		}
		if _, err = write.Write(append(raw, 0)); err != nil {
			return err
		}
		for messages.Scan() {
			var reply struct {
				ID     int
				Result json.RawMessage
			}
			if err = json.Unmarshal(messages.Bytes(), &reply); err != nil {
				return err
			}
			if reply.ID == id {
				return json.Unmarshal(reply.Result, result)
			}
		}
		return errors.New("browser stopped")
	}
	var target struct{ TargetID string }
	var attached struct{ SessionID string }
	if call("Target.createTarget", map[string]any{"url": "about:blank"}, &target) != nil ||
		call("Target.attachToTarget", map[string]any{"targetId": target.TargetID, "flatten": true}, &attached) != nil || attached.SessionID == "" {
		return nil, errors.New("Chromium failed to start. Check its sandbox and run as an unprivileged user")
	}
	session = attached.SessionID
	var ack struct{}
	if call("Network.enable", struct{}{}, &ack) != nil ||
		call("Network.setBlockedURLs", map[string]any{"urls": []string{"http://*", "https://*", "file:*", "ftp:*", "ws:*", "wss:*"}}, &ack) != nil ||
		call("Network.emulateNetworkConditions", map[string]any{"offline": true, "latency": 0, "downloadThroughput": 0, "uploadThroughput": 0}, &ack) != nil {
		return nil, errors.New("could not isolate Chromium networking")
	}
	// Evaluate only the trusted bundle. Pass all author input by value in a
	// separate protocol message so it never becomes part of the script.
	var fn struct{ Result struct{ ObjectID string } }
	if call("Runtime.evaluate", map[string]any{"expression": string(bundle) + "\n;exportMu"}, &fn) != nil || fn.Result.ObjectID == "" {
		return nil, errors.New("could not load Mu PNG renderer")
	}
	var result struct{ Result struct{ Value *Output } }
	if call("Runtime.callFunctionOn", map[string]any{
		"objectId": fn.Result.ObjectID, "functionDeclaration": "function(input){return this(input)}",
		"arguments": []any{map[string]any{"value": input}}, "awaitPromise": true, "returnByValue": true,
	}, &result) != nil || result.Result.Value == nil {
		return nil, errors.New("isolated Chromium export failed or exceeded the response limit")
	}
	return result.Result.Value, nil
}
