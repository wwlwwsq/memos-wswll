package ai

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseProjectMemoryUnwrapsNestedText(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "plain memory",
			raw:  `{"memory":"- 用户计划周末去杭州\n- 预算 2500 元"}`,
			want: "- 用户计划周末去杭州\n- 预算 2500 元",
		},
		{
			name: "python dict around current memory",
			raw:  `{"memory":"{'currentMemory': '用户计划周末去杭州，预算2500元，偏好住在飞来峰景区附近。'}"}`,
			want: "用户计划周末去杭州，预算2500元，偏好住在飞来峰景区附近。",
		},
		{
			name: "python dict of facts becomes bullet lines",
			raw:  `{"memory": "{'budget': '2500', 'details': {'highway': '800', 'hotel': '1280', 'food': '2500'}}"}`,
			want: "- budget: 2500\n- details:\n  - food: 2500\n  - highway: 800\n  - hotel: 1280",
		},
		{
			name: "wrapper key at the top level",
			raw:  `{"currentMemory":"用户偏好安静的寺庙"}`,
			want: "用户偏好安静的寺庙",
		},
		{
			name: "nested object memory",
			raw:  `{"memory":{"currentMemory":"- 计划去京都\n- 偏好安静"}}`,
			want: "- 计划去京都\n- 偏好安静",
		},
		{
			name: "list memory",
			raw:  `{"memory":["- 计划去京都","偏好安静"]}`,
			want: "- 计划去京都\n- 偏好安静",
		},
		{
			name: "double encoded json string",
			raw:  `{"memory":"{\"currentMemory\": \"- 用户预算 2500\"}"}`,
			want: "- 用户预算 2500",
		},
		{
			name: "python dict with escaped newlines",
			raw:  `{"memory":"{'currentMemory': '- 用户计划去京都\\n- 偏好安静的寺庙'}"}`,
			want: "- 用户计划去京都\n- 偏好安静的寺庙",
		},
		{
			name: "empty memory falls back to current memory",
			raw:  `{"memory":"  ","currentMemory":"- 旧事实"}`,
			want: "- 旧事实",
		},
		{
			name: "fenced json inside memory",
			raw:  "{\"memory\":\"```json\\n{\\\"memory\\\": \\\"- 纯文本\\\"}\\n```\"}",
			want: "- 纯文本",
		},
		{
			name: "python tuple becomes bullets",
			raw:  `{"memory":"('预算 2500', '住在飞来峰附近')"}`,
			want: "- 预算 2500\n- 住在飞来峰附近",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			memory, err := parseProjectMemory(tt.raw)
			require.NoError(t, err)
			require.Equal(t, tt.want, memory)
		})
	}
}

func TestParseProjectMemoryRejectsEmptyOrBrokenReplies(t *testing.T) {
	tests := []struct {
		name string
		raw  string
	}{
		{name: "empty object", raw: `{}`},
		{name: "empty memory", raw: `{"memory":""}`},
		{name: "blank memory", raw: `{"memory":"  "}`},
		{name: "broken object", raw: `{"memory":`},
		{name: "broken python dict", raw: `{'memory': 'unterminated}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseProjectMemory(tt.raw)
			require.ErrorIs(t, err, ErrUnusableResponse)
		})
	}
}

func TestParseProjectMemoryTruncatesLongText(t *testing.T) {
	raw, err := json.Marshal(map[string]string{"memory": strings.Repeat("字", MaxProjectMemoryRunes+25)})
	require.NoError(t, err)
	memory, err := parseProjectMemory(string(raw))
	require.NoError(t, err)
	require.Len(t, []rune(memory), MaxProjectMemoryRunes)
}

func TestSummarizeProjectMemoryStoresPlainText(t *testing.T) {
	var instruction, input string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/chat/completions") {
			var body struct {
				Messages []struct {
					Role    string `json:"role"`
					Content string `json:"content"`
				} `json:"messages"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err == nil && len(body.Messages) > 1 {
				instruction = body.Messages[0].Content
				input = body.Messages[1].Content
			}
		}
		content, err := json.Marshal(map[string]string{
			"memory": "{'currentMemory': '用户计划周末去杭州，预算2500元。'}",
		})
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		reply := map[string]any{
			"id": "chatcmpl-1",
			"choices": []map[string]any{
				{
					"index":         0,
					"finish_reason": "stop",
					"message":       map[string]any{"role": "assistant", "content": string(content)},
				},
			},
		}
		_ = json.NewEncoder(w).Encode(reply)
	}))
	defer upstream.Close()

	memory, err := SummarizeProjectMemory(t.Context(), ProviderConfig{Type: ProviderOllama, Endpoint: upstream.URL}, "qwen3:0.6b", "{'currentMemory': '旧事实：预算2500元'}", []MemoryExchange{{Question: "周末去哪", Answer: "杭州"}})
	require.NoError(t, err)
	require.Equal(t, "用户计划周末去杭州，预算2500元。", memory)
	require.Contains(t, instruction, "plain text lines")
	require.Contains(t, input, "旧事实：预算2500元")
	require.NotContains(t, input, "{'currentMemory'")
}
