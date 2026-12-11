package feature

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"streamly/app/authz"
	"streamly/app/facades"
	"streamly/tests"
)

// McpSuite drives the MCP endpoint like an AI client would.
type McpSuite struct {
	suite.Suite
	tests.TestCase
	tok *APITokensSuite
}

func TestMcpSuite(t *testing.T) { suite.Run(t, new(McpSuite)) }

func (s *McpSuite) SetupTest() {
	s.tok = &APITokensSuite{TestCase: s.TestCase}
	s.tok.SetT(s.T())
	s.tok.SetupTest()
}

func (s *McpSuite) TearDownTest()  { s.tok.TearDownTest() }
func (s *McpSuite) TearDownSuite() { _ = facades.Cache().Flush() }

func (s *McpSuite) rpc(token, body string) (int, map[string]any) {
	rec := &statusRecorder{}
	req := s.Http(rec).WithHeader("Content-Type", "application/json")
	if token != "" {
		req = req.WithHeader("Authorization", "Bearer "+token)
	}
	res, err := req.Post("/mcp", strings.NewReader(body))
	s.Require().NoError(err)
	content, _ := res.Content()
	var out map[string]any
	_ = json.Unmarshal([]byte(content), &out)
	return statusCode(res, rec), out
}

func (s *McpSuite) TestAgentFlow() {
	_, owner := s.tok.acc.account(authz.RoleOwner, nil)
	full, _ := s.tok.token(owner, "full")
	read, _ := s.tok.token(owner, "read")

	code, _ := s.rpc("", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	s.Equal(401, code, "a token is required")

	code, res := s.rpc(full, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`)
	s.Require().Equal(200, code)
	result := res["result"].(map[string]any)
	s.Equal("2025-03-26", result["protocolVersion"])
	s.Equal("streamly", result["serverInfo"].(map[string]any)["name"])

	code, _ = s.rpc(full, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	s.Equal(202, code)

	_, res = s.rpc(full, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	tools := res["result"].(map[string]any)["tools"].([]any)
	s.GreaterOrEqual(len(tools), 15)

	_, res = s.rpc(full, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_broadcasts","arguments":{}}}`)
	call := res["result"].(map[string]any)
	s.Equal(false, call["isError"], call)

	_, res = s.rpc(full, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"get_account","arguments":{}}}`)
	s.Contains(res["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"], "all_accounts")

	// Errors come back as tool errors the model can read.
	_, res = s.rpc(full, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"start_broadcast","arguments":{"id":"01a20000-0000-7000-8000-000000000000"}}}`)
	call = res["result"].(map[string]any)
	s.Equal(true, call["isError"])
	s.Contains(call["content"].([]any)[0].(map[string]any)["text"], "Not found")

	// A read-only token can look but not act.
	_, res = s.rpc(read, `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"start_broadcast","arguments":{"id":"01a20000-0000-7000-8000-000000000000"}}}`)
	s.Contains(res["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"], "permission")

	_, res = s.rpc(full, `{"jsonrpc":"2.0","id":7,"method":"nope"}`)
	s.Equal(float64(-32601), res["error"].(map[string]any)["code"])

	code, _ = s.rpc("", "")
	s.Equal(401, code)
}

func (s *McpSuite) TestOpenAPIIsServed() {
	res, err := s.Http(s.T()).Get("/api/openapi.json")
	s.Require().NoError(err)
	content, _ := res.Content()
	var spec map[string]any
	s.Require().NoError(json.Unmarshal([]byte(content), &spec))
	s.Equal("3.1.0", spec["openapi"])
}
