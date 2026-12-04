package sidecar

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

func TestServerInterleavesCommandsAndHostReplies(t *testing.T) {
	plugin, host := net.Pipe()
	defer plugin.Close()
	defer host.Close()
	if err := host.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	srv := New(plugin, plugin)
	done := make(chan error, 1)
	go func() {
		done <- srv.Serve(func(ctx context.Context, command string, _ json.RawMessage) (interface{}, error) {
			switch command {
			case "build":
				var out HostOK
				err := srv.CallHost(ctx, "host/operation.start", struct{}{}, &out)
				return out, err
			case "status":
				return srv.DataDir(), nil
			default:
				return nil, errors.New("unexpected command")
			}
		})
	}()
	send := func(body string) {
		t.Helper()
		if _, err := fmt.Fprintf(host, "Content-Length: %d\r\n\r\n%s", len(body), body); err != nil {
			t.Fatal(err)
		}
	}
	reader := bufio.NewReader(host)
	receive := func() message {
		t.Helper()
		raw, err := readFrame(reader)
		if err != nil {
			t.Fatal(err)
		}
		var m message
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	send(`{"jsonrpc":"2.0","id":"initialize","method":"plugin/initialize","params":{"dataDir":"plugin-data"}}`)
	if reply := receive(); string(reply.ID) != `"initialize"` || !strings.Contains(string(reply.Result), `"pluginApi":"1.3.0"`) {
		t.Fatalf("initialize: %+v", reply)
	}
	send(`{"jsonrpc":"2.0","id":101,"method":"command/invoke","params":{"command":"build","args":{}}}`)
	reverse := receive()
	if reverse.Method != "host/operation.start" || string(reverse.ID) == "" {
		t.Fatalf("reverse call: %+v", reverse)
	}
	send(`{"jsonrpc":"2.0","id":102,"method":"command/invoke","params":{"command":"status","args":{}}}`)
	if reply := receive(); string(reply.ID) != "102" || string(reply.Result) != `"plugin-data"` {
		t.Fatalf("status: %+v", reply)
	}
	send(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"ok":true}}`, reverse.ID))
	if reply := receive(); string(reply.ID) != "101" || string(reply.Result) != `{"ok":true}` {
		t.Fatalf("build: %+v", reply)
	}
	send(`{"jsonrpc":"2.0","id":103,"method":"unknown"}`)
	if reply := receive(); reply.Error == nil || reply.Error.Code != MethodNotFound {
		t.Fatalf("unknown method: %+v", reply)
	}
	send(`{"jsonrpc":"2.0","id":104,"method":"plugin/shutdown"}`)
	if reply := receive(); string(reply.ID) != "104" || string(reply.Result) != "null" {
		t.Fatalf("shutdown: %+v", reply)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestInvalidContentLength(t *testing.T) {
	for _, frame := range []string{
		"Content-Type: application/json\r\n\r\n{}",
		"Content-Length: 2\r\nContent-Length: 2\r\n\r\n{}",
		"Content-Length: 8388609\r\n\r\n",
		"Content-Length: 3\r\n\r\n{}",
	} {
		if _, err := readFrame(bufio.NewReader(strings.NewReader(frame))); err == nil {
			t.Errorf("accepted %q", frame)
		}
	}
}
