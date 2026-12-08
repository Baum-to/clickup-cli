package comment

import (
	"regexp"
	"strings"
)

// ClickUp's REST API shows comment_text literally, so "**bold**" arrives with its
// asterisks. Formatting renders only from the structured "comment" array:
// Quill-style ops where a line's block format (header, list, quote, code block)
// sits on the "\n" that ends the line. markdownBlocks builds that array; it is
// the same shape the official ClickUp MCP sends for Markdown comments.

var (
	mdHeader  = regexp.MustCompile(`^(#{1,6})\s+(.*)$`)
	mdCheck   = regexp.MustCompile(`^(\s*)[-*+]\s+\[([ xX])\]\s+(.*)$`)
	mdBullet  = regexp.MustCompile(`^(\s*)[-*+]\s+(.*)$`)
	mdOrdered = regexp.MustCompile(`^(\s*)\d+[.)]\s+(.*)$`)
	mdQuote   = regexp.MustCompile(`^>\s?(.*)$`)
	mdCode    = regexp.MustCompile("^`([^`\n]+)`")
	mdLink    = regexp.MustCompile(`^\[([^\]\n]+)\]\(([^)\s]+)\)`)
	mdBold    = regexp.MustCompile(`^\*\*([^*\n]+?)\*\*`)
	mdStrike  = regexp.MustCompile(`^~~([^~\n]+?)~~`)
	mdItalic  = regexp.MustCompile(`^\*([^*\s](?:[^*\n]*[^*\s])?)\*`)
)

// attrs is the attribute set of one op; nil means plain text.
type attrs map[string]interface{}

func (a attrs) with(key string, val interface{}) attrs {
	out := attrs{}
	for k, v := range a {
		out[k] = v
	}
	out[key] = val
	return out
}

// textBlock is a text op with optional attributes (nil attributes are omitted).
func textBlock(text string, a attrs) mentionBlock {
	b := mentionBlock{Text: text}
	if len(a) > 0 {
		b.Attributes = a
	}
	return b
}

// inlineBlocks converts one line of Markdown text into ops: bold, italic,
// strikethrough, inline code and links. Formatting nested inside bold, italic,
// strikethrough or link text is kept (a link inside bold stays a bold link).
func inlineBlocks(text string, a attrs) []mentionBlock {
	var out []mentionBlock
	plainStart := 0
	flush := func(end int) {
		if end > plainStart {
			out = append(out, textBlock(text[plainStart:end], a))
		}
	}
	for i := 0; i < len(text); {
		rest := text[i:]
		var m []string
		var produced []mentionBlock
		switch {
		case rest[0] == '`':
			if m = mdCode.FindStringSubmatch(rest); m != nil {
				produced = []mentionBlock{textBlock(m[1], a.with("code", true))}
			}
		case rest[0] == '[':
			if m = mdLink.FindStringSubmatch(rest); m != nil {
				produced = inlineBlocks(m[1], a.with("link", m[2]))
			}
		case strings.HasPrefix(rest, "**"):
			if m = mdBold.FindStringSubmatch(rest); m != nil {
				produced = inlineBlocks(m[1], a.with("bold", true))
			}
		case strings.HasPrefix(rest, "~~"):
			if m = mdStrike.FindStringSubmatch(rest); m != nil {
				produced = inlineBlocks(m[1], a.with("strike", true))
			}
		case rest[0] == '*':
			// Italic only at word edges, so "a*b*c" and "2 * 3 * 4" stay as typed.
			if i > 0 && (isWordChar(text[i-1]) || text[i-1] == '*') {
				break
			}
			if m = mdItalic.FindStringSubmatch(rest); m != nil {
				end := i + len(m[0])
				if end < len(text) && (isWordChar(text[end]) || text[end] == '*') {
					m = nil
					break
				}
				produced = inlineBlocks(m[1], a.with("italic", true))
			}
		}
		if m == nil {
			i++
			continue
		}
		flush(i)
		out = append(out, produced...)
		i += len(m[0])
		plainStart = i
	}
	flush(len(text))
	return out
}

// blockFormat returns the line format and the line's content for one Markdown
// line, or nil when the line is a plain paragraph line.
func blockFormat(line string) (attrs, string) {
	withIndent := func(a attrs, lead string) attrs {
		if n := len(strings.ReplaceAll(lead, "\t", "  ")) / 2; n > 0 {
			a["indent"] = n
		}
		return a
	}
	if m := mdHeader.FindStringSubmatch(line); m != nil {
		level := len(m[1])
		if level > 3 {
			level = 3
		}
		return attrs{"header": level}, m[2]
	}
	if m := mdCheck.FindStringSubmatch(line); m != nil {
		state := "checked"
		if m[2] == " " {
			state = "unchecked"
		}
		return withIndent(attrs{"list": state}, m[1]), m[3]
	}
	if m := mdBullet.FindStringSubmatch(line); m != nil {
		return withIndent(attrs{"list": "bullet"}, m[1]), m[2]
	}
	if m := mdOrdered.FindStringSubmatch(line); m != nil {
		return withIndent(attrs{"list": "ordered"}, m[1]), m[2]
	}
	if m := mdQuote.FindStringSubmatch(line); m != nil {
		return attrs{"blockquote": map[string]interface{}{}}, m[1]
	}
	return nil, line
}

// markdownBlocks converts Markdown into ClickUp comment ops. It covers what reads
// well in a comment: headings (# to ###), bold, italic, strikethrough, inline
// code, links, bullet / numbered / check lists (two spaces per nesting level),
// quotes and fenced code blocks. Tables and rules are not ClickUp comment
// formats, so they stay as plain text.
func markdownBlocks(body string) []mentionBlock {
	var out []mentionBlock
	inCode := false
	for _, line := range strings.Split(strings.TrimRight(body, "\n"), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inCode = !inCode
			continue
		}
		if inCode {
			if line != "" {
				out = append(out, textBlock(line, nil))
			}
			out = append(out, textBlock("\n", attrs{"code-block": map[string]interface{}{"code-block": true}}))
			continue
		}
		format, content := blockFormat(line)
		out = append(out, inlineBlocks(content, nil)...)
		out = append(out, textBlock("\n", format))
	}
	return out
}

// hasFormatting reports whether any op carries formatting or is a mention tag.
func hasFormatting(blocks []mentionBlock) bool {
	for _, b := range blocks {
		if len(b.Attributes) > 0 || b.Type != "" {
			return true
		}
	}
	return false
}

// applyMentions resolves @username in the text of each op (not inside code or
// link text) into ClickUp user tags. It returns the new ops and the usernames it
// resolved.
func applyMentions(blocks []mentionBlock, members map[string]workspaceMember) ([]mentionBlock, []string) {
	var out []mentionBlock
	var resolved []string
	for _, b := range blocks {
		_, isCode := b.Attributes["code"]
		_, isLink := b.Attributes["link"]
		if b.Type != "" || isCode || isLink || !strings.Contains(b.Text, "@") {
			out = append(out, b)
			continue
		}
		split, names := buildCommentBlocks(b.Text, members)
		if len(names) == 0 {
			out = append(out, b)
			continue
		}
		for _, s := range split {
			if s.Type == "" {
				s.Attributes = b.Attributes
			}
			out = append(out, s)
		}
		resolved = append(resolved, names...)
	}
	return out, resolved
}

// commentPayload is the request body for a comment, reply or edit. Markdown is
// sent as structured ops (and @mentions as user tags when members is non-nil);
// text with neither goes as plain comment_text, exactly as typed. plain skips
// the Markdown conversion.
func commentPayload(body string, plain bool, members map[string]workspaceMember) (map[string]interface{}, []string) {
	blocks := []mentionBlock{textBlock(body, nil)}
	if !plain {
		blocks = markdownBlocks(body)
	}
	var resolved []string
	if len(members) > 0 && strings.Contains(body, "@") {
		blocks, resolved = applyMentions(blocks, members)
	}
	if hasFormatting(blocks) {
		return map[string]interface{}{"comment": blocks}, resolved
	}
	return map[string]interface{}{"comment_text": body}, resolved
}
