package comment

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// opsJSON renders ops as compact JSON lines for readable assertions.
func opsJSON(t *testing.T, blocks []mentionBlock) []string {
	t.Helper()
	var out []string
	for _, b := range blocks {
		j, err := json.Marshal(b)
		require.NoError(t, err)
		out = append(out, string(j))
	}
	return out
}

func plainText(blocks []mentionBlock) string {
	var sb strings.Builder
	for _, b := range blocks {
		sb.WriteString(b.Text)
	}
	return sb.String()
}

func TestCommentPayload_PlainTextStaysCommentText(t *testing.T) {
	for _, body := range []string{
		"Deployed to staging",
		"[vcosec-build:86abc] claimed",
		"Claimed by T3 thread: t3-thread://x/y",
		"snake_case_name and 2 * 3 * 4",
		"line one\nline two",
	} {
		payload, resolved := commentPayload(body, false, nil)
		assert.Equal(t, map[string]interface{}{"comment_text": body}, payload, body)
		assert.Nil(t, resolved)
	}
}

func TestCommentPayload_PlainFlagSkipsMarkdown(t *testing.T) {
	payload, _ := commentPayload("**bold**", true, nil)
	assert.Equal(t, map[string]interface{}{"comment_text": "**bold**"}, payload)
}

func TestMarkdownBlocks_BlockFormats(t *testing.T) {
	body := "**Done:** see [PR](https://x.test/1)\n\n## Next\n- a `b`\n  - nested\n1. one\n- [ ] todo\n- [x] done\n> q"
	ops := opsJSON(t, markdownBlocks(body))

	for _, want := range []string{
		`{"text":"Done:","attributes":{"bold":true}}`,
		`{"text":"PR","attributes":{"link":"https://x.test/1"}}`,
		`{"text":"\n","attributes":{"header":2}}`,
		`{"text":"b","attributes":{"code":true}}`,
		`{"text":"\n","attributes":{"list":"bullet"}}`,
		`{"text":"\n","attributes":{"indent":1,"list":"bullet"}}`,
		`{"text":"\n","attributes":{"list":"ordered"}}`,
		`{"text":"\n","attributes":{"list":"unchecked"}}`,
		`{"text":"\n","attributes":{"list":"checked"}}`,
		`{"text":"\n","attributes":{"blockquote":{}}}`,
	} {
		assert.Contains(t, ops, want)
	}
	assert.Equal(t, "Done: see PR\n\nNext\na b\nnested\none\ntodo\ndone\nq\n", plainText(markdownBlocks(body)))
}

func TestMarkdownBlocks_NestedInlineAndCodeBlock(t *testing.T) {
	ops := opsJSON(t, markdownBlocks("**bold [link](https://x.test)** and *it* ~~old~~\n```\nx = 1\n```"))
	assert.Contains(t, ops, `{"text":"link","attributes":{"bold":true,"link":"https://x.test"}}`)
	assert.Contains(t, ops, `{"text":"it","attributes":{"italic":true}}`)
	assert.Contains(t, ops, `{"text":"old","attributes":{"strike":true}}`)
	assert.Equal(t, []string{
		`{"text":"x = 1"}`,
		`{"text":"\n","attributes":{"code-block":{"code-block":true}}}`,
	}, ops[len(ops)-2:])
}

func TestMarkdownBlocks_HeaderLevelCapsAtThree(t *testing.T) {
	ops := opsJSON(t, markdownBlocks("##### deep"))
	assert.Contains(t, ops, `{"text":"\n","attributes":{"header":3}}`)
}

func TestMarkdownBlocks_NoItalicInsideWords(t *testing.T) {
	for _, body := range []string{"a*b*c", "2 * 3 * 4", "file_*name*_x"} {
		assert.False(t, hasFormatting(markdownBlocks(body)), body)
	}
}

func TestCommentPayload_MarkdownWithMentions(t *testing.T) {
	members := membersMap("alice", 200)
	payload, resolved := commentPayload("**Heads up** @alice, see `@alice`", false, members)

	assert.Equal(t, []string{"alice"}, resolved)
	blocks, ok := payload["comment"].([]mentionBlock)
	require.True(t, ok)
	ops := opsJSON(t, blocks)
	assert.Contains(t, ops, `{"text":"Heads up","attributes":{"bold":true}}`)
	assert.Contains(t, ops, `{"type":"tag","user":{"id":200}}`)
	// A mention inside inline code stays literal.
	assert.Contains(t, ops, `{"text":"@alice","attributes":{"code":true}}`)
}

func TestCommentPayload_MentionOnlyStillTags(t *testing.T) {
	payload, resolved := commentPayload("Hey @alice check this", false, membersMap("alice", 200))
	assert.Equal(t, []string{"alice"}, resolved)
	blocks := payload["comment"].([]mentionBlock)
	assert.Equal(t, []string{
		`{"text":"Hey "}`,
		`{"type":"tag","user":{"id":200}}`,
		`{"text":" check this"}`,
		`{"text":"\n"}`,
	}, opsJSON(t, blocks))
}
