package guard

import (
	"regexp"
	"strconv"
	"strings"
)

// Text helpers for shell commands. These are ports of the segment, push and
// rm logic in the hosted engine; testdata/guard-vectors.json holds both engines
// to the same verdicts.

var (
	// $( and ( open a subshell; <( and >( open a process substitution.
	leadParen  = regexp.MustCompile(`^(?:[<>]?\(|\$\()+`)
	trailParen = regexp.MustCompile(`\)+$`)
	shortFlags = regexp.MustCompile(`^-[a-zA-Z]+$`)
	globChars  = regexp.MustCompile(`[*?\[]`)
	globOnlyRE = regexp.MustCompile(`^[.*?!]*$`)
	bracketRE  = regexp.MustCompile(`\[.*\]`)
)

var trunkSet = map[string]bool{"hee-haw": true, "main": true, "master": true, "trunk": true}

// cleanToken drops backticks and command-substitution parens. Quotes and
// backslashes are already gone: the lexer removes them as it reads.
func cleanToken(t string) string {
	t = strings.ReplaceAll(t, "`", "")
	t = leadParen.ReplaceAllString(t, "")
	return trailParen.ReplaceAllString(t, "")
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

func isBlank(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\v' || c == '\f' }

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// ansiC decodes the body of $'...' starting at s[i] (just after the opening
// quote). It returns the text, the index after the closing quote, and whether
// the quote was closed.
func ansiC(s string, i int) (string, int, bool) {
	var b strings.Builder
	for i < len(s) {
		c := s[i]
		if c == '\'' {
			return b.String(), i + 1, true
		}
		if c != '\\' || i+1 >= len(s) {
			b.WriteByte(c)
			i++
			continue
		}
		e := s[i+1]
		i += 2
		digits := func(max int, ok func(byte) bool) int {
			n := 0
			for n < max && i+n < len(s) && ok(s[i+n]) {
				n++
			}
			return n
		}
		switch {
		case e == 'x' || e == 'u' || e == 'U':
			max := map[byte]int{'x': 2, 'u': 4, 'U': 8}[e]
			n := digits(max, isHex)
			if n == 0 {
				b.WriteByte(e)
				break
			}
			v, _ := strconv.ParseUint(s[i:i+n], 16, 32)
			b.WriteRune(rune(v))
			i += n
		case e >= '0' && e <= '7':
			i--
			n := digits(3, func(c byte) bool { return c >= '0' && c <= '7' })
			v, _ := strconv.ParseUint(s[i:i+n], 8, 32)
			b.WriteRune(rune(v & 0xff))
			i += n
		default:
			switch e {
			case 'a':
				b.WriteByte(7)
			case 'b':
				b.WriteByte(8)
			case 'e', 'E':
				b.WriteByte(27)
			case 'f':
				b.WriteByte(12)
			case 'n':
				b.WriteByte(10)
			case 'r':
				b.WriteByte(13)
			case 't':
				b.WriteByte(9)
			case 'v':
				b.WriteByte(11)
			default:
				b.WriteByte(e) // \\ \' \" \? and any other escaped character: the character itself
			}
		}
	}
	return b.String(), i, false
}

type lexSeg struct {
	tok    []string
	nested []string // quoted text in this segment, to be read again as commands
	// scoped is set from the first (, backquote, here-document or compound keyword on: from there a segment may
	// sit in a subshell, branch or loop.
	scoped bool
	// alone is set for an unscoped segment outside a comment with only ; or newline (or nothing) on both sides.
	alone bool
}

var shellKeyword = map[string]bool{
	"if": true, "then": true, "else": true, "elif": true, "while": true, "until": true, "for": true, "do": true,
	"case": true, "select": true, "function": true, "coproc": true, "time": true, "!": true, "{": true,
}

// lexCommand is a shell-word lexer over the whole command. It reads single
// quotes, double quotes, backslash escapes, $'..' and $".." as it goes, splits
// words on unquoted blanks and segments on unquoted ; && || | & and newline.
//
// Per word it emits every reading a rule might care about: the whole word,
// the word cut at its first unquoted redirection, and the word cut at its
// first < or > however quoted. Quoted text that holds blanks or operators is
// also lexed again as a command of its own (sh -c 'git push origin main').
// The returned index is the first unterminated quote, or -1.
func lexCommand(cmd string) (segs []lexSeg, unterminated int) {
	unterminated = -1
	var cur, nested []string
	var scoped, joined, comment bool // joined: a | or & since the last segment
	var word strings.Builder
	started := false
	cut := -1 // index in word of the first unquoted redirection

	flushWord := func() {
		if !started {
			return
		}
		w := word.String()
		forms := []string{cleanToken(w)}
		if cut >= 0 {
			forms = append(forms, cleanToken(w[:cut]))
		}
		if i := strings.IndexAny(w, "<>"); i >= 0 {
			forms = append(forms, cleanToken(w[:i]))
		}
		for k, f := range forms {
			dup := false
			for _, g := range forms[:k] {
				dup = dup || g == f
			}
			if f == "" || dup || (k > 0 && allDigits(f)) {
				continue
			}
			cur = append(cur, f)
		}
		// A word that holds a blank or an operator outside any single quoted
		// fragment (git\ push, git' 'push) is a command in disguise: lex it again.
		if strings.ContainsAny(w, " \t\r\v\f\n;&|") {
			nested = append(nested, w)
		}
		word.Reset()
		started, cut = false, -1
	}
	endSegment := func() {
		flushWord()
		if len(cur) > 0 || len(nested) > 0 {
			scoped = scoped || len(cur) > 0 && shellKeyword[cur[0]]
			segs = append(segs, lexSeg{tok: cur, nested: nested, scoped: scoped, alone: !scoped && !joined && !comment})
			joined = joined && comment
		}
		cur, nested = nil, nil
	}
	quoted := func(text string) {
		started = true
		word.WriteString(text)
		if strings.ContainsAny(text, " \t\r\v\f\n;&|") {
			nested = append(nested, text)
		}
	}
	unclosed := func(at int) {
		if unterminated < 0 {
			unterminated = at
		}
	}

	for i := 0; i < len(cmd); {
		c := cmd[i]
		switch {
		case isBlank(c):
			flushWord()
			i++
		case c == '\n' || c == ';' || c == '|' || c == '&':
			endSegment()
			if c == '|' || c == '&' {
				joined = true
				if len(segs) > 0 {
					segs[len(segs)-1].alone = false
				}
			}
			comment = comment && c != '\n'
			i++
		case c == '\\':
			if i+1 < len(cmd) && cmd[i+1] != '\n' { // backslash-newline is a line continuation
				started = true
				word.WriteByte(cmd[i+1])
			}
			i += 2
		case c == '\'':
			j := strings.IndexByte(cmd[i+1:], '\'')
			if j < 0 {
				unclosed(i)
				quoted(cmd[i+1:])
				i = len(cmd)
				break
			}
			quoted(cmd[i+1 : i+1+j])
			i += j + 2
		case c == '"' || (c == '$' && i+1 < len(cmd) && cmd[i+1] == '"'):
			if c == '$' {
				i++ // $"..." is a locale-translated double-quoted string
			}
			var b strings.Builder
			j, closed := i+1, false
			for j < len(cmd) {
				if cmd[j] == '\\' && j+1 < len(cmd) {
					// In double quotes a backslash escapes only $ ` " \ and newline
					// (a backslash-newline vanishes); any other backslash is literal.
					switch n := cmd[j+1]; n {
					case '\n':
						j += 2
					case '$', '`', '"', '\\':
						b.WriteByte(n)
						j += 2
					default:
						b.WriteByte('\\')
						j++
					}
				} else if cmd[j] == '"' {
					closed = true
					j++
					break
				} else {
					b.WriteByte(cmd[j])
					j++
				}
			}
			if !closed {
				unclosed(i)
			}
			started = true
			quoted(b.String())
			i = j
		case c == '$' && i+1 < len(cmd) && cmd[i+1] == '\'':
			text, next, closed := ansiC(cmd, i+2)
			if !closed {
				unclosed(i + 1)
			}
			quoted(text)
			i = next
		case c == '<' || c == '>':
			scoped = scoped || strings.HasPrefix(cmd[i:], "<<")
			if cut < 0 {
				cut = word.Len()
			}
			started = true
			word.WriteByte(c)
			i++
		default:
			comment = comment || c == '#' && !started
			scoped = scoped || c == '(' || c == '`'
			started = true
			word.WriteByte(c)
			i++
		}
	}
	endSegment()
	return segs, unterminated
}

// segments splits a command into simple commands of tokens. Fail-closed:
// every reading of a word is a token, quoted text is read again as a command,
// and an unterminated quote is also read as if it were not there.
func segments(cmd string) (out [][]string) {
	segs, bad := lexCommand(cmd)
	var nested []string
	for _, s := range segs {
		if len(s.tok) > 0 {
			out = append(out, s.tok)
		}
		nested = append(nested, s.nested...)
	}
	for _, n := range nested {
		out = append(out, segments(n)...)
	}
	if bad >= 0 {
		out = append(out, segments(cmd[:bad]+cmd[bad+1:])...)
	}
	return out
}

func isGit(t string) bool { return t == "git" || strings.HasSuffix(t, "/git") }

func indexFrom(toks []string, want string, from int) int {
	for i := from; i < len(toks); i++ {
		if toks[i] == want {
			return i
		}
	}
	return -1
}

func trunkRef(t string) (trunk, plus bool) {
	plus = strings.HasPrefix(t, "+")
	r := t
	if plus {
		r = t[1:]
	}
	if i := strings.Index(r, "="); i >= 0 {
		r = r[i+1:]
	}
	if i := strings.LastIndex(r, ":"); i >= 0 {
		r = r[i+1:]
	}
	r = strings.TrimPrefix(r, "refs/")
	r = strings.TrimPrefix(r, "heads/")
	return trunkSet[r], plus
}

const (
	ruleForcePush  = "force-push-trunk"
	ruleDirectPush = "direct-push-trunk"
)

// pushRule returns the push rule a command trips, or nil. Fail-closed: in any
// segment where git runs push, every later token is read as a possible
// destination, so --repo, =-forms and push options cannot hide a trunk ref. A
// push with no explicit destination is then judged by the branch in cwd.
func pushRule(cmd, cwd string) *pushHit {
	for _, tok := range segments(cmd) {
		g := -1
		for i, t := range tok {
			if isGit(t) {
				g = i
				break
			}
		}
		if g < 0 {
			continue
		}
		p := indexFrom(tok, "push", g+1)
		if p < 0 {
			continue
		}
		force, hit := false, false
		for _, t := range tok[p+1:] {
			switch {
			case t == "--all" || t == "--mirror" || t == "--branches":
				hit = true
			case strings.HasPrefix(t, "--force"):
				force = true
			case shortFlags.MatchString(t):
				force = force || strings.Contains(t, "f")
			}
			if trunk, plus := trunkRef(t); trunk {
				hit = true
				force = force || plus
			}
		}
		if hit {
			if force {
				return &pushHit{rule: ruleForcePush}
			}
			return &pushHit{rule: ruleDirectPush}
		}
	}
	return implicitPush(cmd, cwd, false, true)
}

// rmTargetDangerous resolves the target segment by segment ("." dropped, ".."
// popped), drops trailing glob-only segments, and refuses what is left when it
// is nothing (root, the working directory, or above it) or just home.
func rmTargetDangerous(raw string) bool {
	t := raw
	for _, p := range []string{"${HOME}", "$HOME"} {
		if strings.HasPrefix(t, p) && (len(t) == len(p) || t[len(p)] == '/') {
			t = "~" + t[len(p):]
			break
		}
	}
	var stack []string
	for _, seg := range strings.Split(t, "/") {
		switch seg {
		case "", ".":
		case "..":
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		default:
			stack = append(stack, seg)
		}
	}
	globOnly := func(seg string) bool {
		return globChars.MatchString(seg) && globOnlyRE.MatchString(bracketRE.ReplaceAllString(seg, ""))
	}
	for len(stack) > 0 && globOnly(stack[len(stack)-1]) {
		stack = stack[:len(stack)-1]
	}
	return len(stack) == 0 || (len(stack) == 1 && stack[0] == "~" && !strings.HasPrefix(t, "/"))
}

func rmDangerous(cmd string) bool {
	for _, tok := range segments(cmd) {
		i := -1
		for j, t := range tok {
			if t == "rm" || strings.HasSuffix(t, "/rm") {
				i = j
				break
			}
		}
		if i < 0 {
			continue
		}
		recursive, endOpts := false, false
		var targets []string
		for _, t := range tok[i+1:] {
			switch {
			case !endOpts && t == "--":
				endOpts = true
			case !endOpts && t == "--recursive":
				recursive = true
			case !endOpts && shortFlags.MatchString(t):
				recursive = recursive || strings.ContainsAny(t, "rR")
			case !endOpts && strings.HasPrefix(t, "--"):
			default:
				targets = append(targets, t)
			}
		}
		if recursive {
			for _, t := range targets {
				if rmTargetDangerous(t) {
					return true
				}
			}
		}
	}
	return false
}
