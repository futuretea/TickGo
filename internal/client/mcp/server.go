package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/futuretea/tickgo/internal/client/store"
)

// MaxMessageBytes caps a single JSON-RPC stdio line at 4 MiB.
const MaxMessageBytes = 4 << 20

const defaultProtocolVersion = "2025-03-26"

var supportedProtocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

// Server serves TickGo MCP tools over newline-delimited JSON-RPC 2.0 stdio streams.
type Server struct {
	store   *store.Store
	version string
}

// NewServer creates a zero-dependency stdio MCP server backed by st.
func NewServer(st *store.Store, version string) *Server {
	if strings.TrimSpace(version) == "" {
		version = "0.1.0"
	}
	return &Server{store: st, version: version}
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Serve processes JSON-RPC 2.0 requests from r and writes newline-delimited JSON responses solely to w.
func (s *Server) Serve(ctx context.Context, r io.Reader, w, errW io.Writer) error {
	br := bufio.NewReaderSize(r, 64*1024)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		line, tooLong, err := readBoundedLine(br, MaxMessageBytes)
		if errors.Is(err, io.EOF) && len(line) == 0 {
			return nil
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("read mcp stdin: %w", err)
		}
		if tooLong {
			if wErr := writeRPCResponse(w, rpcResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &rpcError{Code: -32600, Message: fmt.Sprintf("request exceeds %d byte limit", MaxMessageBytes)},
			}); wErr != nil {
				return wErr
			}
			continue
		}
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			if errors.Is(err, io.EOF) {
				return nil
			}
			continue
		}
		if resp, send := s.handleFrame(ctx, trimmed, errW); send {
			if wErr := writeRPCResponse(w, resp); wErr != nil {
				return wErr
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
	}
}

func (s *Server) handleFrame(ctx context.Context, raw []byte, errW io.Writer) (rpcResponse, bool) {
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   &rpcError{Code: -32700, Message: fmt.Sprintf("parse error: %v", err)},
		}, true
	}
	// JSON-RPC notifications omit "id" and MUST NOT receive a response.
	isNotification := len(bytes.TrimSpace(req.ID)) == 0
	if isNotification {
		return rpcResponse{}, false
	}
	if req.JSONRPC != "2.0" {
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32600, Message: "invalid jsonrpc version, expected 2.0"},
		}, true
	}
	result, rpcErr := s.dispatch(ctx, req.Method, req.Params, errW)
	if rpcErr != nil {
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: rpcErr}, true
	}
	return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: result}, true
}

func (s *Server) dispatch(ctx context.Context, method string, params json.RawMessage, errW io.Writer) (any, *rpcError) {
	switch method {
	case "initialize":
		return s.handleInitialize(params), nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": toolDefinitions()}, nil
	case "tools/call":
		return s.handleToolCall(ctx, params, errW)
	default:
		return nil, &rpcError{Code: -32601, Message: fmt.Sprintf("method %q not found", method)}
	}
}

func (s *Server) handleInitialize(params json.RawMessage) map[string]any {
	var in struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(params, &in)
	proto := defaultProtocolVersion
	if slices.Contains(supportedProtocolVersions, in.ProtocolVersion) {
		proto = in.ProtocolVersion
	}
	return map[string]any{
		"protocolVersion": proto,
		"capabilities": map[string]any{
			"tools": map[string]any{},
		},
		"serverInfo": map[string]any{
			"name":    "tickgo",
			"version": s.version,
		},
	}
}

func readBoundedLine(br *bufio.Reader, maxBytes int) ([]byte, bool, error) {
	var buf []byte
	for {
		frag, err := br.ReadSlice('\n')
		if len(buf)+len(frag) > maxBytes {
			// Drain remainder of oversized line so framing recovers cleanly.
			for errors.Is(err, bufio.ErrBufferFull) {
				_, err = br.ReadSlice('\n')
			}
			return nil, true, nil
		}
		buf = append(buf, frag...)
		if !errors.Is(err, bufio.ErrBufferFull) {
			return buf, false, err
		}
	}
}

func writeRPCResponse(w io.Writer, resp rpcResponse) error {
	b, err := json.Marshal(resp)
	if err != nil {
		return fmt.Errorf("marshal mcp response: %w", err)
	}
	b = append(b, '\n')
	_, err = w.Write(b)
	return err
}
