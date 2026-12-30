package main

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// These tests compare the site's Reference page with the program: every command, flag and config field is in one of
// its tables, by the row's first code span, and nothing else is. A new one fails here until the page has it.
const referencePage = "../../site/src/content/docs/docs/reference.md"

// notForPeople are what the page leaves out: the subcommands Code Factory runs itself, and the startup flags that are
// only for tests or development.
var (
	internalCommands = []string{"gh", "git-credential", "launch", "spool", "statusline"}
	developerFlags   = []string{"choose-folder", "plugin", "remote-idle", "screen-check", "slow-recovery", "tmux-late", "tmux-limit", "worker-tmux-socket"}
)

// ownBlocks are the blocks of the config file Code Factory writes for itself: the page has each as one row.
var ownBlocks = []string{"workers[].cloud", "workers[].wallDisplay"}

// source is one of this package's files, parsed.
func source(t *testing.T, name string) *ast.File {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// stringLiteral is the text e is written as, when it is a string literal.
func stringLiteral(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}

// notDefining are what the files call on flag or a flag set that defines no flag.
var notDefining = []string{"Arg", "NArg", "NewFlagSet", "Parse", "SetOutput"}

// flagsIn are the flags the file defines on set (flag or fs), each with its default when that is written as text or as
// a time. It fails on a call it can't read, so that a flag defined another way (StringVar, say) isn't missed.
func flagsIn(t *testing.T, file, set string) map[string]string {
	t.Helper()
	out := map[string]string{}
	ast.Inspect(source(t, file), func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if x, ok := sel.X.(*ast.Ident); !ok || x.Name != set || slices.Contains(notDefining, sel.Sel.Name) {
			return true
		}
		if !slices.Contains([]string{"Bool", "Duration", "Int", "String"}, sel.Sel.Name) {
			t.Fatalf("%s calls %s.%s, which this test can't read: teach flagsIn what flag it defines, or add it to notDefining", file, set, sel.Sel.Name)
		}
		name, ok := stringLiteral(call.Args[0])
		if !ok {
			t.Fatalf("%s defines a flag with %s.%s whose name isn't written as text: this test can't read it", file, set, sel.Sel.Name)
		}
		if sel.Sel.Name == "Duration" {
			out[name] = duration(call.Args[1])
		} else {
			out[name], _ = stringLiteral(call.Args[1])
		}
		return true
	})
	if len(out) == 0 {
		t.Fatalf("%s defines no flags on %s: this test no longer reads them", file, set)
	}
	return out
}

// duration is a time written as 3*time.Minute, as the page has it: 3m. One written another way is "unreadable", which
// the page never has, so that its flag fails rather than going unchecked.
func duration(e ast.Expr) string {
	if times, ok := e.(*ast.BinaryExpr); ok && times.Op == token.MUL {
		n, isNumber := times.X.(*ast.BasicLit)
		unit, isUnit := times.Y.(*ast.SelectorExpr)
		if isNumber && isUnit {
			if short, ok := map[string]string{"Second": "s", "Minute": "m", "Hour": "h"}[unit.Sel.Name]; ok {
				return n.Value + short
			}
		}
	}
	return "unreadable"
}

// casesIn are the commands the file's `switch cmd` statements run.
func casesIn(t *testing.T, file string) []string {
	t.Helper()
	found := map[string]bool{}
	ast.Inspect(source(t, file), func(n ast.Node) bool {
		sw, ok := n.(*ast.SwitchStmt)
		if !ok {
			return true
		}
		if tag, ok := sw.Tag.(*ast.Ident); !ok || tag.Name != "cmd" {
			return true
		}
		for _, stmt := range sw.Body.List {
			for _, e := range stmt.(*ast.CaseClause).List {
				if name, ok := stringLiteral(e); ok {
					found[name] = true
				}
			}
		}
		return true
	})
	if len(found) == 0 {
		t.Fatalf("%s runs no commands: this test no longer reads them", file)
	}
	return slices.Sorted(maps.Keys(found))
}

// subcommands are what main compares its first argument with.
func subcommands(t *testing.T) []string {
	t.Helper()
	found := map[string]bool{}
	ast.Inspect(source(t, "main.go"), func(n ast.Node) bool {
		eq, ok := n.(*ast.BinaryExpr)
		if !ok || eq.Op != token.EQL {
			return true
		}
		if at, ok := eq.X.(*ast.IndexExpr); ok {
			if sel, ok := at.X.(*ast.SelectorExpr); ok && sel.Sel.Name == "Args" {
				if name, ok := stringLiteral(eq.Y); ok {
					found[name] = true
				}
			}
		}
		return true
	})
	return slices.Sorted(maps.Keys(found))
}

// row is a row of one of the page's tables: the code span it starts with, and its line.
type row struct{ code, line string }

var (
	rowStart = regexp.MustCompile("^\\| `([^`]+)`")
	heading  = regexp.MustCompile("^#{2,3} (.*)$")
)

// referenceRows are the page's rows by the heading (## or ###) they are under.
func referenceRows(t *testing.T) map[string][]row {
	t.Helper()
	b, err := os.ReadFile(referencePage)
	if err != nil {
		t.Fatal(err)
	}
	out, under := map[string][]row{}, ""
	for _, line := range strings.Split(string(b), "\n") {
		if m := heading.FindStringSubmatch(line); m != nil {
			under = m[1]
		} else if m := rowStart.FindStringSubmatch(line); m != nil {
			out[under] = append(out[under], row{m[1], line})
		}
	}
	return out
}

// flagRows are the flags among rows, by name.
func flagRows(rows []row) map[string]string {
	out := map[string]string{}
	for _, r := range rows {
		if strings.HasPrefix(r.code, "-") {
			name, _, _ := strings.Cut(strings.TrimLeft(r.code, "-"), " ")
			out[name] = r.line
		}
	}
	return out
}

// same fails unless the page has just what the program has.
func same(t *testing.T, what string, page, program []string) {
	t.Helper()
	for _, name := range program {
		if !slices.Contains(page, name) {
			t.Errorf("%s %s isn't on the Reference page (%s)", what, name, referencePage)
		}
	}
	for _, name := range page {
		if !slices.Contains(program, name) {
			t.Errorf("the Reference page has %s %s, which the program doesn't", what, name)
		}
	}
}

func TestReferencePageHasEveryStartupFlag(t *testing.T) {
	program := flagsIn(t, "main.go", "flag")
	for _, name := range developerFlags {
		if _, ok := program[name]; !ok {
			t.Errorf("developerFlags has -%s, which the program doesn't", name)
		}
		delete(program, name)
	}
	page := flagRows(referenceRows(t)["Startup flags"])
	same(t, "startup flag", slices.Sorted(maps.Keys(page)), slices.Sorted(maps.Keys(program)))
	for name, def := range program {
		if def != "" && !strings.Contains(page[name], "`"+def+"`") {
			t.Errorf("the Reference page doesn't have -%s's default, %s: %s", name, def, page[name])
		}
	}
}

func TestReferencePageHasEveryCommandAndItsFlags(t *testing.T) {
	files := map[string]string{"cloud": "cloud.go", "remote": "remote.go", "workers": "workers.go"}
	if got, want := subcommands(t), slices.Sorted(slices.Values(append(slices.Collect(maps.Keys(files)), internalCommands...))); !slices.Equal(got, want) {
		t.Fatalf("main runs the subcommands %q; these tests know %q: put a new one on the Reference page and in files, or in internalCommands", got, want)
	}
	rows := referenceRows(t)
	shared := flagRows(rows["Flags for every command"])
	for name, file := range files {
		section := rows["code-factory "+name]
		var commands []string
		for _, r := range section {
			if rest, ok := strings.CutPrefix(r.code, "code-factory "+name+" "); ok {
				command, _, _ := strings.Cut(rest, " ")
				commands = append(commands, command)
			}
		}
		same(t, "command "+name, commands, casesIn(t, file))
		page := flagRows(section)
		maps.Copy(page, shared)
		same(t, "flag of "+name, slices.Sorted(maps.Keys(page)), slices.Sorted(maps.Keys(flagsIn(t, file, "fs"))))
	}
}

// configFields calls field with each field of the config file under v, by its path: repos[].labels.ready. v's lists
// have an entry each, or a new one is taken, so every field is reached.
func configFields(v reflect.Value, path string, field func(path string, v reflect.Value)) {
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			v = reflect.New(v.Type().Elem())
		}
		v = v.Elem()
	}
	switch {
	case slices.Contains(ownBlocks, path):
		field(path, v)
	case v.Kind() == reflect.Slice && v.Type().Elem().Kind() == reflect.Struct:
		entry := reflect.Zero(v.Type().Elem())
		if v.Len() > 0 {
			entry = v.Index(0)
		}
		configFields(entry, path+"[]", field)
	case v.Kind() == reflect.Struct:
		for i := range v.NumField() {
			f := v.Type().Field(i)
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if name == "" || name == "-" {
				continue
			}
			configFields(v.Field(i), strings.TrimPrefix(path+"."+name, "."), field)
		}
	default:
		field(path, v)
	}
}

func TestReferencePageHasEveryConfigFieldAndItsDefault(t *testing.T) {
	file := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(file, []byte(`{"repos": [{"name": "o/r"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	// The defaults: what a field left out loads as, and those that stay unset in the file.
	defaults := map[string]string{
		"defaultModel":                 cfg.GlobalModel(),
		"defaultAccountUsageCap":       fmt.Sprint(config.DefaultUsageCap),
		"accounts[].usageCap":          fmt.Sprint(config.DefaultUsageCap),
		"machineImplementersAtOnce":    fmt.Sprint(config.DefaultImplementersAtOnce),
		"workers[].implementersAtOnce": fmt.Sprint(config.DefaultImplementersAtOnce),
		"repos[].issuesPerGroup":       fmt.Sprint(config.DefaultIssuesPerGroup),
	}
	var program []string
	configFields(reflect.ValueOf(cfg), "", func(path string, v reflect.Value) {
		program = append(program, path)
		if path != "repos[].name" && !slices.Contains(ownBlocks, path) && !v.IsZero() {
			defaults[path] = fmt.Sprint(v.Interface())
			if v.Kind() == reflect.Slice { // as the file has it
				b, err := json.Marshal(v.Interface())
				if err != nil {
					t.Fatal(err)
				}
				defaults[path] = string(b)
			}
		}
	})
	page := map[string]string{}
	for _, rows := range referenceRows(t) {
		for _, r := range rows {
			if !strings.HasPrefix(r.code, "-") && !strings.HasPrefix(r.code, "code-factory") {
				page[r.code] = r.line
			}
		}
	}
	same(t, "config field", slices.Sorted(maps.Keys(page)), program)
	for path, def := range defaults {
		// The columns: the field, where it is in Settings, its default, what it is.
		cells := strings.Split(page[path], "|")
		if len(cells) < 5 || !strings.Contains(cells[3], "`"+def+"`") {
			t.Errorf("the Reference page doesn't have %s's default, %s: %s", path, def, page[path])
		}
	}
}
