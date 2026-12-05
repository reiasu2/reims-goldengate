package sidecar

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func TestServerInterleavesCommandsAndWaitsForShutdown(t *testing.T) {
	plugin, host := net.Pipe()
	defer plugin.Close()
	defer host.Close()
	if err := host.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	srv := New(plugin, plugin)
	done := make(chan error, 1)
	entered := make(chan struct{})
	closed := make(chan struct{})
	go func() {
		done <- srv.Serve(func(ctx context.Context, command string, _ json.RawMessage) (interface{}, error) {
			switch command {
			case "build":
				close(entered)
				<-ctx.Done()
				return context.Cause(ctx).Error(), nil
			case "status":
				return srv.DataDir(), nil
			default:
				return nil, errors.New("unexpected command")
			}
		}, func() { close(closed) })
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
	if reply := receive(); string(reply.ID) != `"initialize"` || !strings.Contains(string(reply.Result), `"pluginApi":"1.2.0"`) {
		t.Fatalf("initialize: %+v", reply)
	}
	send(`{"jsonrpc":"2.0","id":101,"method":"command/invoke","params":{"command":"build","args":{}}}`)
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("handler was not called")
	}
	send(`{"jsonrpc":"2.0","id":102,"method":"command/invoke","params":{"command":"status","args":{}}}`)
	if reply := receive(); string(reply.ID) != "102" || string(reply.Result) != `"plugin-data"` {
		t.Fatalf("status: %+v", reply)
	}
	send(`{"jsonrpc":"2.0","id":103,"method":"unknown"}`)
	if reply := receive(); reply.Error == nil || reply.Error.Code != MethodNotFound {
		t.Fatalf("unknown method: %+v", reply)
	}
	send(`{"jsonrpc":"2.0","id":104,"method":"plugin/shutdown"}`)
	if reply := receive(); string(reply.ID) != "101" || string(reply.Result) != `"sidecar shutdown"` {
		t.Fatalf("build: %+v", reply)
	}
	if reply := receive(); string(reply.ID) != "104" || string(reply.Result) != "null" {
		t.Fatalf("shutdown: %+v", reply)
	}
	<-closed
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestServerEOFAndFramingFailurePropagateShutdownCause(t *testing.T) {
	for _, trailing := range []string{"", "partial header"} {
		t.Run(trailing, func(t *testing.T) {
			reader, writer := io.Pipe()
			defer reader.Close()
			defer writer.Close()
			var output bytes.Buffer
			rpc := New(reader, &output)
			entered := make(chan context.Context, 1)
			closed := make(chan struct{})
			done := make(chan error, 1)
			go func() {
				done <- rpc.Serve(func(ctx context.Context, _ string, _ json.RawMessage) (interface{}, error) {
					entered <- ctx
					<-ctx.Done()
					return nil, &RPCError{Code: -32004, Message: `GG_OPERATION_NOT_FOUND: operation "id" not found`}
				}, func() { close(closed) })
			}()
			body := `{"jsonrpc":"2.0","id":1,"method":"command/invoke","params":{"command":"operation-status"}}`
			if _, err := fmt.Fprintf(writer, "Content-Length: %d\r\n\r\n%s", len(body), body); err != nil {
				t.Fatal(err)
			}
			ctx := <-entered
			if _, err := fmt.Fprint(writer, trailing); err != nil {
				t.Fatal(err)
			}
			writer.Close()
			select {
			case err := <-done:
				if trailing == "" && err != nil || trailing != "" && !errors.Is(err, io.ErrUnexpectedEOF) {
					t.Fatalf("unexpected Serve error: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("Serve hung on shutdown")
			}
			<-closed
			if !errors.Is(context.Cause(ctx), ErrShutdown) {
				t.Fatalf("invocation context lost shutdown cause: %v", context.Cause(ctx))
			}
			response, err := readFrame(bufio.NewReader(&output))
			var reply message
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(response, &reply); err != nil || reply.Error == nil ||
				reply.Error.Code != -32004 || reply.Error.Message != `GG_OPERATION_NOT_FOUND: operation "id" not found` {
				t.Fatalf("unexpected error response: %s", response)
			}
		})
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
