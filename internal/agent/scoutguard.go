package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
)

// The scout guard keeps the scout read-only (#468). The scout's definition cannot: a `Bash(pattern)`
// entry in a subagent's `tools` grants the whole Bash tool and narrows no command, and a
// `Tool(pattern)` entry in its `disallowedTools` removes the whole tool from it. So the scout's entry
// in the --agents file carries a PreToolUse hook on Bash, `harness scout-guard`, which the CLI runs for
// the scout's calls only: it refuses (exit 2) a command that rewrites the checkout, commits or pushes,
// and gives no decision otherwise, so the session's rules and the sandbox still apply. The guard reads
// the command string: a command hidden from it (built at run time and decoded, for one) gets past it,
// which is accepted, since the scout's read-only state is a correctness property, not a credential
// boundary; the session's deny rules and the sandbox keep the credential out of reach.

// ScoutGuardSubcommand is the harness subcommand of the scout's PreToolUse hook.
const ScoutGuardSubcommand = "scout-guard"

// scoutGuardCommand is the hook command of the scout guard: `<harness> scout-guard`.
func scoutGuardCommand(exe string) string {
	return shellQuote(exe) + " " + ScoutGuardSubcommand
}

// scoutRewritingTargets are the make targets that rewrite the checkout or build into it.
var scoutRewritingTargets = []string{"fmt", "clean", "build", "dist", "skill", "install-skill"}

// scoutWritingCommands are commands that write files whatever their arguments.
var scoutWritingCommands = []string{"gofmt", "goimports", "mkdir", "rmdir", "touch", "rm", "mv", "cp", "ln", "tee", "truncate", "chmod", "chown", "patch", "dd", "install"}

// scoutGitReads are the git subcommands the scout may run: they read the repository only. Any other
// subcommand is refused, commit, push, rm and mv included.
var scoutGitReads = []string{"status", "diff", "log", "show", "ls-tree", "ls-files", "blame", "grep", "rev-parse", "describe", "cat-file", "merge-base", "shortlog", "rev-list", "show-ref", "name-rev", "version", "help"}

// scoutGoWrites are the go subcommands that rewrite the checkout; `go mod` is refused with tidy, vendor,
// init and edit.
var scoutGoWrites = []string{"fmt", "fix", "generate", "get", "work"}

// ScoutGuard reads a PreToolUse hook input and decides on the scout's Bash call: refused, with the
// reason, or no decision. An input it cannot read is refused: the guard fails closed.
func ScoutGuard(input io.Reader) (reason string, refused bool) {
	var in struct {
		ToolName  string `json:"tool_name"`
		ToolInput struct {
			Command *string `json:"command"`
		} `json:"tool_input"`
	}
	if err := json.NewDecoder(input).Decode(&in); err != nil {
		return "the scout guard cannot read the hook input: " + err.Error(), true
	}
	if in.ToolName != "" && in.ToolName != "Bash" {
		return "", false
	}
	if in.ToolInput.Command == nil {
		return "the scout guard found no command in the hook input", true
	}
	return ScoutRefuses(*in.ToolInput.Command)
}

// ScoutRefuses decides whether the scout may run a Bash command: it refuses each command that rewrites
// the checkout (`make fmt`, `gofmt`, `golangci-lint run --fix`, `go mod tidy`, `find -delete`, …), any git
// subcommand but the reads, and a redirection of output to a file. It looks at every simple command of
// the line, those of `$(…)`, backticks, `sh -c`, `eval`, `env -S` and `find -exec` included, and through
// `env`, `xargs`, `timeout`, `nice`, `stdbuf` and the like.
// A line it cannot parse is refused.
func ScoutRefuses(command string) (reason string, refused bool) {
	p := &shellParser{s: []rune(command)}
	if err := p.parse(0); err != nil {
		return "the scout guard cannot parse the command (" + err.Error() + "), so it refuses it", true
	}
	for _, target := range p.redirects {
		if target != "/dev/null" {
			return fmt.Sprintf("the scout is read-only: it may not redirect output to %s", target), true
		}
	}
	for _, words := range p.cmds {
		if r, ok := scoutRefusesSimple(words, 0); ok {
			return r, true
		}
	}
	return "", false
}

// scoutRefusesSimple checks one simple command, its wrappers unwrapped. depth bounds the nested
// `sh -c` and `eval` scripts.
func scoutRefusesSimple(words []string, depth int) (string, bool) {
	words, script := unwrap(words)
	if script != "" {
		return nested(script, depth)
	}
	if len(words) == 0 {
		return "", false
	}
	name := filepath.Base(words[0])
	args := words[1:]
	readOnly := "the scout is read-only: it may not run " + strings.Join(words, " ")
	switch name {
	case "sh", "bash", "dash", "zsh", "ksh":
		script, ok := shellScript(args)
		if !ok {
			return "", false
		}
		return nested(script, depth)
	case "eval":
		return nested(strings.Join(args, " "), depth)
	case "make", "gmake":
		for _, t := range makeTargets(args) {
			if slices.Contains(scoutRewritingTargets, t) {
				return readOnly + " (make " + t + " rewrites the checkout)", true
			}
		}
	case "golangci-lint":
		for _, a := range args {
			if a == "--fix" || strings.HasPrefix(a, "--fix=") {
				return readOnly + " (--fix rewrites the checkout)", true
			}
		}
		if sub := firstOperand(args, nil); sub == "fmt" || sub == "migrate" || sub == "custom" {
			return readOnly, true
		}
	case "git":
		sub := firstOperand(args, []string{"-C", "-c", "--git-dir", "--work-tree", "--namespace"})
		if !slices.Contains(scoutGitReads, sub) {
			return readOnly + " (only git's read subcommands are the scout's)", true
		}
		for _, a := range args {
			if a == "--output" || strings.HasPrefix(a, "--output=") {
				return readOnly + " (--output writes a file)", true
			}
		}
	case "find":
		return findRefuses(args, depth)
	case "go":
		sub, rest := operand(args)
		if slices.Contains(scoutGoWrites, sub) {
			return readOnly, true
		}
		if modSub, _ := operand(rest); sub == "mod" && slices.Contains([]string{"tidy", "vendor", "init", "edit"}, modSub) {
			return readOnly, true
		}
	case "sed", "perl":
		for _, a := range args {
			if a == "--in-place" || strings.HasPrefix(a, "--in-place=") || (strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.ContainsRune(a, 'i')) {
				return readOnly + " (it edits in place)", true
			}
		}
	default:
		if slices.Contains(scoutWritingCommands, name) {
			return readOnly, true
		}
	}
	return "", false
}

// maxNesting bounds the scripts of `sh -c` and `eval` within one another.
const maxNesting = 8

func nested(script string, depth int) (string, bool) {
	if depth >= maxNesting {
		return "the scout guard refuses a command nested this deep", true
	}
	p := &shellParser{s: []rune(script)}
	if err := p.parse(0); err != nil {
		return "the scout guard cannot parse the command (" + err.Error() + "), so it refuses it", true
	}
	for _, target := range p.redirects {
		if target != "/dev/null" {
			return fmt.Sprintf("the scout is read-only: it may not redirect output to %s", target), true
		}
	}
	for _, words := range p.cmds {
		if r, ok := scoutRefusesSimple(words, depth+1); ok {
			return r, true
		}
	}
	return "", false
}

// unwrap drops what precedes the command proper: grouping words, variable assignments, and the
// commands that run another one (`env`, `xargs`, `timeout`, `nohup`, `nice`, …) with their options.
// When `env -S` names the command as one string, unwrap returns that string, with the words after it,
// as a script to check instead.
func unwrap(words []string) (rest []string, script string) {
	for len(words) > 0 {
		w := words[0]
		switch {
		case w == "(" || w == "{" || w == "!" || w == "}" || w == ")":
			words = words[1:]
		case isAssignment(w):
			words = words[1:]
		default:
			switch filepath.Base(w) {
			case "command", "exec", "nohup", "time", "builtin":
				words = skipOptions(words[1:], nil)
			case "nice":
				words = skipOptions(words[1:], []string{"-n", "--adjustment"})
			case "stdbuf":
				words = skipOptions(words[1:], []string{"-i", "-o", "-e", "--input", "--output", "--error"})
			case "env":
				var split string
				var ok bool
				if words, split, ok = envOptions(words[1:]); ok {
					return nil, strings.Join(append([]string{split}, quoteAll(words)...), " ")
				}
			case "xargs":
				words = skipOptions(words[1:], []string{"-I", "-n", "-P", "-L", "-d", "-E", "-s", "-a", "--max-args", "--max-procs", "--delimiter", "--arg-file"})
			case "timeout":
				words = skipOptions(words[1:], []string{"-s", "--signal", "-k", "--kill-after"})
				if len(words) > 0 {
					words = words[1:] // the duration
				}
			default:
				return words, ""
			}
		}
	}
	return words, ""
}

// envOptions drops env's leading options and assignments. The argument of -S (--split-string) is the
// command env runs, split as words: it is returned as split, with ok true, and the words after it.
func envOptions(words []string) (rest []string, split string, ok bool) {
	for len(words) > 0 {
		w := words[0]
		switch {
		case w == "--":
			return words[1:], "", false
		case w == "-S" || w == "--split-string":
			if len(words) < 2 {
				return nil, "", false
			}
			return words[2:], words[1], true
		case strings.HasPrefix(w, "--split-string="):
			return words[1:], strings.TrimPrefix(w, "--split-string="), true
		case w == "-u" || w == "--unset" || w == "-C" || w == "--chdir":
			words = words[min(2, len(words)):]
		case strings.HasPrefix(w, "--") || isAssignment(w):
			words = words[1:]
		case strings.HasPrefix(w, "-") && len(w) > 1:
			// A cluster of short options: -u and -C take the rest of the word or the next word as their
			// argument, and so does -S, whose argument is the command.
			cluster, consumed := w[1:], false
			for i, c := range cluster {
				if c != 'u' && c != 'C' && c != 'S' {
					continue
				}
				arg, next := cluster[i+1:], 1
				if arg == "" {
					if len(words) < 2 {
						return nil, "", false
					}
					arg, next = words[1], 2
				}
				if c == 'S' {
					return words[next:], arg, true
				}
				words, consumed = words[next:], true
				break
			}
			if !consumed {
				words = words[1:]
			}
		default:
			return words, "", false
		}
	}
	return words, "", false
}

// quoteAll shell-quotes each word, so that words already split stay whole in a script.
func quoteAll(words []string) []string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = shellQuote(w)
	}
	return out
}

// findWrites are the actions of find that delete or write files themselves.
var findWrites = []string{"-delete", "-fprint", "-fprint0", "-fprintf", "-fls"}

// findRefuses checks find's actions: those that write, and the command of each -exec, -execdir, -ok
// and -okdir, up to its `;` or `+`.
func findRefuses(args []string, depth int) (string, bool) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if slices.Contains(findWrites, a) {
			return "the scout is read-only: it may not run find " + a, true
		}
		if a != "-exec" && a != "-execdir" && a != "-ok" && a != "-okdir" {
			continue
		}
		j := i + 1
		for j < len(args) && args[j] != ";" && args[j] != "+" {
			j++
		}
		if r, ok := scoutRefusesSimple(args[i+1:j], depth+1); ok {
			return r, true
		}
		i = j
	}
	return "", false
}

// skipOptions drops leading options; one of withArg also drops the word after it.
func skipOptions(words, withArg []string) []string {
	for len(words) > 0 {
		w := words[0]
		switch {
		case w == "--":
			return words[1:]
		case slices.Contains(withArg, w):
			words = words[min(2, len(words)):]
		case strings.HasPrefix(w, "-") || isAssignment(w):
			words = words[1:]
		default:
			return words
		}
	}
	return words
}

func isAssignment(w string) bool {
	name, _, ok := strings.Cut(w, "=")
	if !ok || name == "" {
		return false
	}
	for i, r := range name {
		if r != '_' && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (i == 0 || r < '0' || r > '9') {
			return false
		}
	}
	return true
}

// shellScript is the script of `sh -c <script>`; false when the shell runs no -c script.
func shellScript(args []string) (string, bool) {
	for i, a := range args {
		if !strings.HasPrefix(a, "-") || strings.HasPrefix(a, "--") {
			continue
		}
		if strings.ContainsRune(a, 'c') && i+1 < len(args) {
			return args[i+1], true
		}
	}
	return "", false
}

// makeTargets are make's operands that are not options, option arguments or variable assignments.
func makeTargets(args []string) []string {
	var out []string
	withArg := []string{"-C", "-f", "-I", "-o", "-W", "--directory", "--file", "--makefile", "--include-dir", "--old-file", "--what-if"}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case slices.Contains(withArg, a):
			i++
		case strings.HasPrefix(a, "-") || isAssignment(a):
		default:
			out = append(out, a)
		}
	}
	return out
}

// operand is the first word that is not an option, and the words after it.
func operand(args []string) (string, []string) {
	for i, a := range args {
		if !strings.HasPrefix(a, "-") {
			return a, args[i+1:]
		}
	}
	return "", nil
}

// firstOperand is the first word that is not an option nor the argument of one of withArg.
func firstOperand(args, withArg []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case slices.Contains(withArg, a):
			i++
		case strings.HasPrefix(a, "-"):
		default:
			return a
		}
	}
	return ""
}

// shellParser splits a shell line into simple commands, each a list of words with its quotes
// removed, and collects the targets of its output redirections. Command substitutions add their own
// commands. It is no full shell: what it cannot read is an error, and the guard refuses the line.
type shellParser struct {
	s         []rune
	i         int
	cmds      [][]string
	redirects []string
}

var errUnbalanced = errors.New("unbalanced quote, parenthesis or backtick")

// parse reads up to stop (')' or '`' for a substitution, 0 for the end of the line).
func (p *shellParser) parse(stop rune) error {
	var cur []string
	var word strings.Builder
	inWord, redirect := false, false
	flush := func() {
		if !inWord {
			return
		}
		w := word.String()
		word.Reset()
		inWord = false
		if redirect {
			p.redirects = append(p.redirects, w)
			redirect = false
			return
		}
		cur = append(cur, w)
	}
	end := func() {
		flush()
		if len(cur) > 0 {
			p.cmds = append(p.cmds, cur)
		}
		cur = nil
	}
	for p.i < len(p.s) {
		c := p.s[p.i]
		p.i++
		switch {
		case stop != 0 && c == stop:
			end()
			return nil
		case c == ' ' || c == '\t':
			flush()
		case c == '\n' || c == ';' || c == '|' || c == '(' || c == ')':
			end()
		case c == '&':
			if p.peek() == '>' {
				flush()
				p.i++
				p.redirectTarget(&redirect)
				continue
			}
			end()
		case c == '>' || c == '<':
			// A file descriptor number before the operator is no word of the command.
			if inWord && isDigits(word.String()) {
				word.Reset()
				inWord = false
			}
			flush()
			if c == '<' {
				if p.peek() == '<' || p.peek() == '(' {
					return errors.New("here-documents and process substitutions are not read")
				}
				p.skipBlank()
				p.discardWord()
				continue
			}
			if p.peek() == '>' || p.peek() == '|' {
				p.i++
			}
			if p.peek() == '&' {
				p.i++ // `>&2` duplicates a descriptor
				if !isDigits(string(p.peekWord())) {
					p.redirectTarget(&redirect)
				} else {
					p.discardWord()
				}
				continue
			}
			p.redirectTarget(&redirect)
		case c == '#' && !inWord:
			for p.i < len(p.s) && p.s[p.i] != '\n' {
				p.i++
			}
		case c == '\\':
			if p.i < len(p.s) {
				if p.s[p.i] != '\n' {
					word.WriteRune(p.s[p.i])
					inWord = true
				}
				p.i++
			}
		case c == '\'':
			j := slices.Index(p.s[p.i:], '\'')
			if j < 0 {
				return errUnbalanced
			}
			word.WriteString(string(p.s[p.i : p.i+j]))
			p.i += j + 1
			inWord = true
		case c == '"':
			if err := p.doubleQuoted(&word); err != nil {
				return err
			}
			inWord = true
		case c == '`':
			if err := p.parse('`'); err != nil {
				return err
			}
			inWord = true
		case c == '$' && p.peek() == '(':
			p.i++
			if err := p.parse(')'); err != nil {
				return err
			}
			inWord = true
		default:
			word.WriteRune(c)
			inWord = true
		}
	}
	if stop != 0 {
		return errUnbalanced
	}
	end()
	return nil
}

// doubleQuoted reads a double-quoted string after its opening quote; substitutions in it add their commands.
func (p *shellParser) doubleQuoted(word *strings.Builder) error {
	for p.i < len(p.s) {
		c := p.s[p.i]
		p.i++
		switch {
		case c == '"':
			return nil
		case c == '\\' && p.i < len(p.s):
			word.WriteRune(p.s[p.i])
			p.i++
		case c == '`':
			if err := p.parse('`'); err != nil {
				return err
			}
		case c == '$' && p.peek() == '(':
			p.i++
			if err := p.parse(')'); err != nil {
				return err
			}
		default:
			word.WriteRune(c)
		}
	}
	return errUnbalanced
}

// redirectTarget marks the next word as the target of an output redirection.
func (p *shellParser) redirectTarget(redirect *bool) {
	p.skipBlank()
	*redirect = true
}

func (p *shellParser) peek() rune {
	if p.i < len(p.s) {
		return p.s[p.i]
	}
	return 0
}

// peekWord is the plain text ahead, up to a blank or an operator.
func (p *shellParser) peekWord() []rune {
	j := p.i
	for j < len(p.s) && !strings.ContainsRune(" \t\n;&|()<>", p.s[j]) {
		j++
	}
	return p.s[p.i:j]
}

// discardWord skips the plain word ahead (an input file or a descriptor number).
func (p *shellParser) discardWord() {
	p.i += len(p.peekWord())
}

func (p *shellParser) skipBlank() {
	for p.i < len(p.s) && (p.s[p.i] == ' ' || p.s[p.i] == '\t') {
		p.i++
	}
}

func isDigits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}
