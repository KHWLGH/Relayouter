package main

// The pinned readers recognize compact JSON fragments before decoding a
// message. Normalize complete lines only, after the scanner has recorded
// their original byte offsets. Never rewrite the session or its hash.
func claudeLines(s string) string {
	return compactClaudeAt("func claudeLine(s *state, b []byte, main bool) {")(s) + `
// Skip quoted text (including escaped quotes) without copying it. A space
// in a prompt or a long tool result must not make a compact line take the
// decoder twice.
func ccCompactLine(b []byte) []byte {
    for i := 0; i < len(b); i++ {
        switch b[i] {
        case '"':
            for {
                n := bytes.IndexByte(b[i+1:], '"')
                if n < 0 { return b }
                i += n+1
                j := i
                for j > 0 && b[j-1] == '\\' { j-- }
                if (i-j)%2 == 0 { break }
            }
        case ' ', '\r', '\t', '\n':
            var buf bytes.Buffer
            if json.Compact(&buf, b) != nil { return nil }
            return buf.Bytes()
        }
    }
    return b
}
`
}

func compactClaudeAt(head string) func(string) string {
	return rewrite(head, head+"\nb = ccCompactLine(b)")
}

func compactClaudeBefore(test string) func(string) string {
	return rewrite(test, "b = ccCompactLine(b)\n"+test)
}

func claudeCopies(s string) string {
	for _, head := range []string{
		"scanThin(f.path, m.off, nil, thinClaude, func(b []byte, _, _ int64) bool {",
		"scanThin(copyFile.path, 0, nil, thinClaude, func(b []byte, _, _ int64) bool {",
	} {
		s = compactClaudeAt(head)(s)
	}
	return s
}
