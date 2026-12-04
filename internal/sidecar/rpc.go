package sidecar

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

const PluginAPI = "1.3.0"
const MethodNotFound = -32601
const maxFrameBytes = 8 << 20

type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (err *RPCError) Error() string { return err.Message }

type message struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

type CommandHandler func(context.Context, string, json.RawMessage) (interface{}, error)

type Server struct {
	input   *bufio.Reader
	output  io.Writer
	done    chan struct{}
	mu      sync.Mutex
	dataDir string
	pending map[string]chan message
	nextID  atomic.Uint64
	writeMu sync.Mutex
}

func New(input io.Reader, output io.Writer) *Server {
	return &Server{input: bufio.NewReaderSize(input, 8192), output: output, done: make(chan struct{}), pending: make(map[string]chan message)}
}

func (s *Server) DataDir() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dataDir
}

func (s *Server) Serve(handle CommandHandler) error {
	ctx, cancel := context.WithCancel(context.Background())
	var invoked sync.WaitGroup
	defer func() {
		cancel()
		close(s.done)
		invoked.Wait()
	}()
	for {
		data, err := readFrame(s.input)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		var req message
		if err := json.Unmarshal(data, &req); err != nil {
			if err := s.respond(json.RawMessage("null"), nil, &RPCError{Code: -32700, Message: err.Error()}); err != nil {
				return err
			}
			continue
		}
		if req.Version != "2.0" {
			if err := s.respond(json.RawMessage("null"), nil, &RPCError{Code: -32600, Message: "expected JSON-RPC 2.0"}); err != nil {
				return err
			}
			continue
		}
		switch req.Method {
		case "":
			s.mu.Lock()
			pending := s.pending[string(req.ID)]
			if pending != nil {
				delete(s.pending, string(req.ID))
				pending <- req
			}
			s.mu.Unlock()
		case "plugin/initialize":
			var init struct {
				DataDir string `json:"dataDir"`
			}
			if err := json.Unmarshal(req.Params, &init); err != nil {
				if err := s.respond(req.ID, nil, &RPCError{Code: -32602, Message: err.Error()}); err != nil {
					return err
				}
				continue
			}
			s.mu.Lock()
			s.dataDir = init.DataDir
			s.mu.Unlock()
			if err := s.respond(req.ID, map[string]interface{}{"pluginApi": PluginAPI, "capabilities": struct{}{}}, nil); err != nil {
				return err
			}
		case "plugin/shutdown":
			return s.respond(req.ID, nil, nil)
		case "command/invoke":
			var cmd struct {
				Command string          `json:"command"`
				Args    json.RawMessage `json:"args"`
			}
			if err := json.Unmarshal(req.Params, &cmd); err != nil {
				if err := s.respond(req.ID, nil, &RPCError{Code: -32602, Message: err.Error()}); err != nil {
					return err
				}
				continue
			}
			invoked.Go(func() {
				result, err := handle(ctx, cmd.Command, cmd.Args)
				if err != nil {
					if rpc, ok := errors.AsType[*RPCError](err); ok {
						_ = s.respond(req.ID, nil, rpc)
					} else {
						_ = s.respond(req.ID, nil, &RPCError{Code: -32000, Message: err.Error()})
					}
					return
				}
				_ = s.respond(req.ID, result, nil)
			})
		default:
			if err := s.respond(req.ID, nil, &RPCError{Code: MethodNotFound, Message: "method not found: " + req.Method}); err != nil {
				return err
			}
		}
	}
}

func (s *Server) CallHost(ctx context.Context, method string, params, out interface{}) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	id := strconv.FormatUint(s.nextID.Add(1), 10)
	response := make(chan message, 1)
	s.mu.Lock()
	s.pending[id] = response
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
	}()
	if err := s.write(message{Version: "2.0", ID: json.RawMessage(id), Method: method, Params: body}); err != nil {
		return err
	}
	select {
	case reply := <-response:
		if reply.Error != nil {
			return reply.Error
		}
		if out != nil {
			return json.Unmarshal(reply.Result, out)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-s.done:
		return io.ErrClosedPipe
	}
}

func (s *Server) respond(id json.RawMessage, result interface{}, rpcErr *RPCError) error {
	if len(id) == 0 {
		return nil
	}
	reply := message{Version: "2.0", ID: id, Error: rpcErr}
	if rpcErr == nil {
		raw, err := json.Marshal(result)
		if err != nil {
			reply.Error = &RPCError{Code: -32603, Message: err.Error()}
		} else {
			reply.Result = raw
		}
	}
	return s.write(reply)
}

func (s *Server) write(msg message) error {
	body, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	select {
	case <-s.done:
		return io.ErrClosedPipe
	default:
	}
	if _, err := fmt.Fprintf(s.output, "Content-Length: %d\r\n\r\n", len(body)); err != nil {
		return err
	}
	_, err = s.output.Write(body)
	return err
}

func readFrame(in *bufio.Reader) ([]byte, error) {
	size := 0
	for lines := 0; lines < 64; lines++ {
		line, err := in.ReadSlice('\n')
		if err != nil {
			if errors.Is(err, io.EOF) && (lines > 0 || len(line) > 0) {
				return nil, io.ErrUnexpectedEOF
			}
			return nil, err
		}
		header := strings.TrimSpace(string(line))
		if header == "" {
			if size == 0 {
				return nil, errors.New("missing Content-Length header")
			}
			body := make([]byte, size)
			if _, err := io.ReadFull(in, body); err != nil {
				if errors.Is(err, io.EOF) {
					err = io.ErrUnexpectedEOF
				}
				return nil, fmt.Errorf("read JSON-RPC body: %w", err)
			}
			return body, nil
		}
		if name, value, ok := strings.Cut(header, ":"); ok && strings.EqualFold(strings.TrimSpace(name), "Content-Length") {
			n, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil || n <= 0 || n > maxFrameBytes || size != 0 {
				return nil, errors.New("invalid Content-Length header")
			}
			size = n
		}
	}
	return nil, errors.New("too many JSON-RPC headers")
}
