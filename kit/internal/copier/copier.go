// Package copier reads the simple part of Copier templates: questions and files
// with Jinja in them. It never runs anything, and it refuses a template that
// needs more, see docs/TEALGOKIT.md.
package copier

import (
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/mitsuhiko/minijinja/minijinja-go/v2"
	"github.com/mitsuhiko/minijinja/minijinja-go/v2/filters"
	"github.com/mitsuhiko/minijinja/minijinja-go/v2/syntax"
	"github.com/mitsuhiko/minijinja/minijinja-go/v2/value"
	"go.yaml.in/yaml/v3"
)

// Template is a directory with a copier.yaml.
type Template struct {
	Questions []*Question
	Known     map[string]any // earlier answers, which count as defaults

	tasks        []yaml.Node
	files        fs.FS
	jinja        *minijinja.Environment
	name         string // of the file with the questions
	subdirectory string
	suffix       string
}

// Question is one entry of copier.yaml.
type Question struct {
	Name        string    `yaml:"-"`
	Type        string    `yaml:"type"`
	Help        string    `yaml:"help"`
	Placeholder string    `yaml:"placeholder"`
	Validator   string    `yaml:"validator"`
	Default     yaml.Node `yaml:"default"`
	When        yaml.Node `yaml:"when"`
	List        yaml.Node `yaml:"choices"`

	Choices []Choice `yaml:"-"`
}

// Choice is one of the answers that a question allows.
type Choice struct {
	Label string
	Value any
}

// File is a file of the new project. Its name has slashes.
type File struct {
	Name string
	Data []byte
	Mode fs.FileMode
}

// answersFile is where Copier keeps the answers for its command update.
const answersFile = ".copier-answers.yml"

// Load reads the questions of a template. One with commands is refused.
func Load(files fs.FS) (*Template, error) { return load(files, false) }

// LoadTrusted also takes a template with commands, which the caller runs.
func LoadTrusted(files fs.FS) (*Template, error) { return load(files, true) }

func load(files fs.FS, trusted bool) (*Template, error) {
	t := &Template{files: files, subdirectory: ".", suffix: ".jinja"}
	var text []byte
	for _, name := range []string{"copier.yaml", "copier.yml"} {
		data, err := fs.ReadFile(files, name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if t.name != "" {
			return nil, errors.New("there is a copier.yaml and a copier.yml")
		}
		t.name, text = name, data
	}
	if t.name == "" {
		return nil, errors.New("it has no copier.yaml, so it is no template")
	}
	var file yaml.Node
	if err := yaml.Unmarshal(text, &file); err != nil {
		return nil, fmt.Errorf("%s: %w", t.name, err)
	}
	if file.Kind == 0 {
		return t, t.environment()
	}
	top := file.Content[0]
	if top.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s: expected questions by name", t.name)
	}
	for i := 0; i < len(top.Content); i += 2 {
		name, entry := top.Content[i].Value, top.Content[i+1]
		var err error
		switch {
		case name == "_subdirectory":
			err = entry.Decode(&t.subdirectory)
		case name == "_templates_suffix":
			err = entry.Decode(&t.suffix)
		case name == "_tasks" && trusted:
			err = entry.Decode(&t.tasks)
		case name == "_min_copier_version" || strings.HasPrefix(name, "_message_"):
		case strings.HasPrefix(name, "_"):
			err = errors.New("tealgokit does not support this setting of Copier. AlgoKit can use the template")
		default:
			var q *Question
			if q, err = question(name, entry); err == nil {
				t.Questions = append(t.Questions, q)
			}
		}
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %s: %w", t.name, top.Content[i].Line, name, err)
		}
	}
	return t, t.environment()
}

func question(name string, entry *yaml.Node) (*Question, error) {
	q := &Question{Name: name}
	if entry.Kind != yaml.MappingNode { // only the default
		q.Default = *entry
	} else {
		for i := 0; i < len(entry.Content); i += 2 {
			switch key := entry.Content[i].Value; key {
			case "type", "help", "placeholder", "validator", "default", "when", "choices", "multiline", "qmark":
			default:
				return nil, fmt.Errorf("tealgokit does not support %q in a question. AlgoKit can use the template", key)
			}
		}
		if err := entry.Decode(q); err != nil {
			return nil, err
		}
	}
	if q.Type == "" {
		q.Type = map[string]string{"!!bool": "bool", "!!int": "int"}[q.Default.Tag]
		if q.Type == "" {
			q.Type = "str"
		}
	}
	if q.Type != "str" && q.Type != "bool" && q.Type != "int" {
		return nil, fmt.Errorf("tealgokit does not support questions of type %s. AlgoKit can use the template", q.Type)
	}
	for i := 0; i < len(q.List.Content); i++ {
		label, one := q.List.Content[i], q.List.Content[i]
		if q.List.Kind == yaml.MappingNode {
			i++
			one = q.List.Content[i]
		} else if one.Kind == yaml.SequenceNode && len(one.Content) == 2 {
			label, one = one.Content[0], one.Content[1]
		}
		if one.Kind != yaml.ScalarNode {
			return nil, errors.New("tealgokit supports only choices that are texts or pairs of texts")
		}
		v, err := q.Cast(one.Value)
		if err != nil {
			return nil, err
		}
		q.Choices = append(q.Choices, Choice{label.Value, v})
	}
	return q, nil
}

func (t *Template) environment() error {
	t.jinja = minijinja.NewEnvironment()
	t.jinja.SetWhitespace(syntax.WhitespaceConfig{KeepTrailingNewline: true})
	t.jinja.SetAutoEscapeFunc(func(string) minijinja.AutoEscape { return minijinja.AutoEscapeNone })
	t.jinja.SetLoader(func(name string) (string, error) {
		data, err := fs.ReadFile(t.files, path.Clean(name))
		return split.ReplaceAllString(string(data), "$1|split("), err
	})
	text := func(name string, change func(string, ...string) (value.Value, error), n int) {
		t.jinja.AddFilter(name, func(_ minijinja.FilterState, v value.Value, args []value.Value, named map[string]value.Value) (value.Value, error) {
			if len(args) != n || len(named) > 0 {
				return value.Undefined(), fmt.Errorf("%s takes %d arguments here", name, n)
			}
			all := []string{v.String()}
			for _, a := range args {
				all = append(all, a.String())
			}
			return change(all[0], all[1:]...)
		})
	}
	t.jinja.AddFunction("pathjoin", func(_ *minijinja.State, args []value.Value, _ map[string]value.Value) (value.Value, error) {
		var parts []string
		for _, a := range args {
			parts = append(parts, a.String())
		}
		return value.FromString(path.Join(parts...)), nil
	})
	// The filters that Copier adds to those of Jinja, as far as the templates of
	// AlgoKit use them.
	text("regex_search", func(s string, args ...string) (value.Value, error) {
		re, err := regexp.Compile(args[0])
		if err != nil || !re.MatchString(s) {
			return value.None(), err
		}
		return value.FromString(re.FindString(s)), nil
	}, 1)
	text("regex_replace", func(s string, args ...string) (value.Value, error) {
		re, err := regexp.Compile(args[0])
		if err != nil {
			return value.Undefined(), err
		}
		to := regexp.MustCompile(`\\(\d)`).ReplaceAllString(strings.ReplaceAll(args[1], "$", "$$"), "$${$1}")
		return value.FromString(re.ReplaceAllString(s, to)), nil
	}, 2)
	t.jinja.AddFilter("to_nice_yaml", func(_ minijinja.FilterState, v value.Value, _ []value.Value, _ map[string]value.Value) (value.Value, error) {
		plain, err := filters.FilterTojson(nil, v, nil, nil)
		if err != nil {
			return plain, err
		}
		var all any // JSON is YAML too
		if err := yaml.Unmarshal([]byte(plain.String()), &all); err != nil {
			return plain, err
		}
		text, err := yaml.Marshal(all)
		return value.FromString(string(text)), err
	})
	return nil
}

// The templates of AlgoKit call one method of a Python text. minijinja has it as
// a filter.
var split = regexp.MustCompile(`(\{[{%][^{}%]*[\w)])\.split\(`)

func (t *Template) render(name, text string, answers map[string]any) (string, error) {
	page, err := t.jinja.TemplateFromNamedString(name, split.ReplaceAllString(text, "$1|split("))
	if err == nil {
		text, err = page.Render(answers)
	}
	if err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	return text, nil
}

// truth reads a text as Copier does, where yes and on are true.
func truth(text string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "true", "yes", "y", "on", "t", "1":
		return true, nil
	case "false", "no", "n", "off", "f", "0", "", "none", "null", "~":
		return false, nil
	}
	return false, fmt.Errorf("%q is neither yes nor no", text)
}

// Cast reads an answer from its text.
func (q *Question) Cast(text string) (any, error) {
	switch q.Type {
	case "bool":
		return truth(text)
	case "int":
		n, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%q is no whole number", text)
		}
		return n, nil
	}
	return text, nil
}

// Answer finds the answer for each question in turn. The given ones count
// first. Then ask is called with the default, or nil, for each question that is
// meant for the user. A question without a default needs an answer.
func (t *Template) Answer(given map[string]string, ask func(q *Question, start any, check func(any) error) (any, error)) (map[string]any, error) {
	answers := map[string]any{"_copier_conf": map[string]any{"answers_file": answersFile}}
	for name, value := range t.Known {
		answers[name] = value
	}
	shown := map[string]any{}
	for _, q := range t.Questions {
		check := func(v any) error {
			if len(q.Choices) > 0 {
				ok := false
				var all []string
				for _, c := range q.Choices {
					ok = ok || c.Value == v
					all = append(all, fmt.Sprint(c.Value))
				}
				if !ok {
					return fmt.Errorf("%v is not one of %s", v, strings.Join(all, ", "))
				}
			}
			answers[q.Name] = v
			problem, err := t.render(q.Name+".validator", q.Validator, answers)
			if problem = strings.TrimSpace(problem); err == nil && problem != "" {
				err = errors.New(problem)
			}
			return err
		}
		fail := func(err error) (map[string]any, error) { return nil, fmt.Errorf("%s: %w", q.Name, err) }

		meant := true
		if !q.When.IsZero() {
			text, err := t.render(q.Name+".when", q.When.Value, answers)
			if err != nil {
				return fail(err)
			}
			if meant, err = truth(text); err != nil {
				return fail(err)
			}
		}
		var answer any
		text, known := given[q.Name]
		if before := t.Known[q.Name]; before != nil && !known {
			text = fmt.Sprint(before)
			q.Default = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: text}
		} else if !known && !q.Default.IsZero() && q.Default.Tag != "!!null" {
			var err error
			if text, err = t.render(q.Name+".default", q.Default.Value, answers); err != nil {
				return fail(err)
			}
		}
		if known || !q.Default.IsZero() && q.Default.Tag != "!!null" {
			var err error
			if answer, err = q.Cast(text); err != nil {
				return fail(err)
			}
		}
		if !known && meant {
			var err error
			if answer, err = ask(q, answer, check); err != nil {
				return fail(err)
			}
		}
		if known || meant {
			if err := check(answer); err != nil {
				return fail(err)
			}
			shown[q.Name] = answer
		}
		answers[q.Name] = answer
	}
	answers["_copier_answers"] = shown
	return answers, nil
}

// Render makes the files of the project.
func (t *Template) Render(answers map[string]any) (files []File, err error) {
	top, err := t.render("_subdirectory", t.subdirectory, answers)
	if err != nil {
		return nil, err
	}
	top = path.Clean(top)
	if info, err := fs.Stat(t.files, top); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("%s: _subdirectory: there is no directory %s", t.name, top)
	}
	seen := map[string]string{}
	err = fs.WalkDir(t.files, top, func(from string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.Name() == ".git" { // of the template itself. In a worktree it is a file
			if e.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if e.IsDir() {
			return nil
		}
		if !e.Type().IsRegular() {
			return fmt.Errorf("%s is no regular file. tealgokit follows no links in a template", from)
		}
		in := from
		if top != "." {
			in = strings.TrimPrefix(from, top+"/")
		}
		if top == "." && (in == t.name || in == ".gitmodules") {
			return nil
		}
		plain, isTemplate := in, t.suffix == ""
		if !isTemplate {
			plain, isTemplate = strings.CutSuffix(in, t.suffix)
		}
		var parts []string
		for part := range strings.SplitSeq(plain, "/") {
			part, err := t.render(from, part, answers)
			if err != nil {
				return err
			}
			if part == "" {
				return nil // the question decided against it
			}
			if part == answersFile { // Copier puts it at the top, wherever the template has it
				parts = nil
			}
			parts = append(parts, part)
		}
		f := File{Name: strings.Join(parts, "/"), Mode: 0o644}
		if !filepath.IsLocal(filepath.FromSlash(f.Name)) {
			return fmt.Errorf("%s: %q is outside of the project", from, f.Name)
		}
		f.Name = path.Clean(f.Name)
		if ofGit(f.Name) {
			return fmt.Errorf("%s: %q would be a file of Git itself, which can run commands", from, f.Name)
		}
		if other, twice := seen[f.Name]; twice {
			return fmt.Errorf("%s and %s both make %s", other, from, f.Name)
		}
		seen[f.Name] = from
		if info, err := e.Info(); err == nil {
			f.Mode |= info.Mode().Perm() & 0o111
		}
		if f.Data, err = fs.ReadFile(t.files, from); err != nil {
			return err
		}
		if isTemplate {
			text, err := t.render(from, string(f.Data), answers)
			if err != nil {
				return err
			}
			f.Data = []byte(text)
		}
		files = append(files, f)
		return nil
	})
	return files, err
}

var shortName = regexp.MustCompile(`(?i)^(git|gitmod|gi7eba)~[0-9]+$`)

// ofGit reports whether a part of a path is .git or .gitmodules, or a name that a
// file system of macOS or Windows takes for one of them: in other letters, with
// characters that nobody sees, with points, spaces or a stream at the end, or
// the short name of Windows.
func ofGit(name string) bool {
	for part := range strings.FieldsFuncSeq(name, func(r rune) bool { return r == '/' || r == '\\' }) {
		part = strings.Map(func(r rune) rune {
			if unicode.In(r, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector) {
				return -1
			}
			return r
		}, part)
		part, _, _ = strings.Cut(part, ":")
		part = strings.TrimRight(part, ". ")
		if strings.EqualFold(part, ".git") || strings.EqualFold(part, ".gitmodules") || shortName.MatchString(part) {
			return true
		}
	}
	return false
}

// Tasks returns the commands of the template. One that is a text is for a shell.
func (t *Template) Tasks(answers map[string]any) (all []*exec.Cmd, err error) {
	for _, task := range t.tasks {
		var parts []string
		text := task.Kind == yaml.ScalarNode
		if text {
			parts = []string{task.Value}
		} else if task.Kind != yaml.SequenceNode || task.Decode(&parts) != nil {
			return nil, fmt.Errorf("%s:%d: _tasks: tealgokit supports only texts and lists of texts", t.name, task.Line)
		}
		for i := range parts {
			if parts[i], err = t.render("_tasks", parts[i], answers); err != nil {
				return nil, err
			}
		}
		if text {
			all = append(all, shell(parts[0]))
		} else if len(parts) > 0 {
			all = append(all, exec.Command(parts[0], parts[1:]...))
		}
	}
	return all, nil
}
