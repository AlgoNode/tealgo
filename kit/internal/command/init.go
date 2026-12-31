package command

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/creachadair/tomledit"
	"github.com/creachadair/tomledit/parser"
	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/tailscale/hujson"
	"golang.org/x/mod/semver"

	"github.com/AlgoNode/tealgo/kit/internal/build"
	"github.com/AlgoNode/tealgo/kit/internal/copier"
	"github.com/AlgoNode/tealgo/kit/internal/files"
	"github.com/AlgoNode/tealgo/kit/internal/project"
	"github.com/AlgoNode/tealgo/kit/template"
)

// start has the options of init. A nil one was not given.
type start struct {
	name, template, url, ref       string
	trust, defaults                bool
	git, bootstrap, ide, workspace *bool
	given                          pairs

	answers  map[string]string
	asked    map[string]bool // names of all questions
	files    fs.FS
	from     string   // names the template in messages
	projects []string // templates of the projects to make, or one empty name

	dir    string             // to make: the workspace, or the project in one
	around *project.Project   // the workspace, or nil
	beside []*project.Project // the projects that were in it before
	made   []string           // directories of the projects
}

func initCommand(a *app) *cobra.Command {
	s := &start{}
	c := &cobra.Command{
		Use: "init [flags]", Short: "Create a project from a template", Args: noArgs,
		Long: "Creates a project in a new directory, or in this one with the name \".\". It asks for what the\n" +
			"options leave open. The project goes into a workspace, a directory for several projects, unless\n" +
			"you say --no-workspace. In a workspace it is added to that one. No file is ever overwritten.",
		RunE: func(*cobra.Command, []string) error { return a.init(s) },
	}
	var names []string
	for _, t := range template.Names {
		names = append(names, t.Name)
	}
	f := c.Flags()
	f.StringVarP(&s.name, "name", "n", "", "name of the project and its directory")
	f.StringVarP(&s.template, "template", "t", "", "one of "+strings.Join(names, ", "))
	f.StringVar(&s.url, "template-url", "", "Git repository or directory with a template of Copier")
	f.StringVar(&s.ref, "template-url-ref", "", "branch, tag or commit of that repository, by default its latest version")
	f.BoolVar(&s.trust, "UNSAFE-SECURITY-accept-template-url", false, "use that template without the question whether you trust it")
	f.BoolVar(&s.defaults, "defaults", false, "take the default answers without asking")
	either(f, &s.git, "git", "no-git", "create a Git repository with a first commit")
	either(f, &s.bootstrap, "bootstrap", "no-bootstrap", "install what the project needs, as project bootstrap all")
	either(f, &s.ide, "ide", "no-ide", "open VS Code")
	either(f, &s.workspace, "workspace", "no-workspace", "put the project into a workspace")
	f.VarP(&s.given, "answer", "a", "answer to a question of the template, can be repeated")
	return c
}

// choice is one of two options that exclude each other, such as --git and
// --no-git. The last one counts.
type choice struct {
	to    **bool
	value bool
}

func (c choice) String() string   { return "" }
func (c choice) Type() string     { return "bool" }
func (c choice) IsBoolFlag() bool { return true }
func (c choice) Set(text string) error {
	v := (text == "true") == c.value
	*c.to = &v
	return nil
}

// either adds both. A name can have its letter behind a comma.
func either(f *pflag.FlagSet, to **bool, yes, no, usage string) {
	yes, y, _ := strings.Cut(yes, ",")
	no, n, _ := strings.Cut(no, ",")
	f.VarPF(choice{to, true}, yes, y, usage).NoOptDefVal = "true"
	f.VarPF(choice{to, false}, no, n, "not --"+yes).NoOptDefVal = "true"
}

// pairs are the values of --answer, which takes a name and a value.
type pairs [][2]string

const between = "\x00"

func (p *pairs) String() string { return "" }
func (p *pairs) Type() string   { return "NAME VALUE" }
func (p *pairs) Set(text string) error {
	name, value, ok := strings.Cut(text, between)
	if !ok {
		return errors.New("it takes a name and a value")
	}
	*p = append(*p, [2]string{name, value})
	return nil
}

// joinAnswers makes one argument of the two values of --answer, since options
// have only one here.
func joinAnswers(args []string) []string {
	at := slices.IndexFunc(args, func(s string) bool { return !strings.HasPrefix(s, "-") })
	if at < 0 || args[at] != "init" && args[at] != "generate" {
		return args
	}
	out := slices.Clone(args[:at+1])
	for i := at + 1; i < len(args); i++ {
		if (args[i] == "-a" || args[i] == "--answer") && i+2 < len(args) {
			out = append(out, "--answer="+args[i+1]+between+args[i+2])
			i += 2
			continue
		}
		out = append(out, args[i])
	}
	return out
}

func terminal() bool {
	return isatty.IsTerminal(os.Stdin.Fd()) && isatty.IsTerminal(os.Stdout.Fd())
}

func confirm(title string, start bool) (bool, error) {
	err := question(huh.NewConfirm().Title(title).Value(&start))
	return start, err
}

func (a *app) init(s *start) error {
	if s.template != "" && s.url != "" {
		return errors.New("cannot use both --template and --template-url")
	}
	if s.ref != "" && s.url == "" {
		return errors.New("--template-url-ref needs --template-url")
	}
	if !terminal() && !s.defaults && (s.bootstrap == nil || s.git == nil) {
		return errors.New("without a terminal, take the default answers with --defaults, or say --bootstrap or --no-bootstrap and --git or --no-git")
	}
	s.answers, s.asked = map[string]string{}, map[string]bool{}
	for _, p := range s.given {
		s.answers[p[0]] = p[1]
	}
	drop, err := a.chooseTemplate(s)
	defer drop()
	if err != nil {
		return err
	}
	if err := a.choosePlace(s); err != nil {
		return err
	}
	made, err := a.render(s)
	if err != nil {
		return err
	}
	for name := range s.answers {
		if !s.asked[name] {
			return fmt.Errorf("nothing is created: the template has no question %s", name)
		}
	}
	if err := made.write(); err != nil {
		return err
	}
	created := []string{s.dir}
	if s.around != nil && s.around.Found {
		created = s.made
	}
	for _, dir := range created {
		fmt.Fprintf(a.out, "Created %s from the template %s\n", build.Show(dir), s.from)
	}
	return a.finish(s, made)
}

// chooseTemplate finds the files of the template. drop removes a clone.
func (a *app) chooseTemplate(s *start) (drop func(), err error) {
	drop = func() {}
	if s.url != "" {
		a.note("Warning: nobody of TealGo has reviewed this template. tealgokit runs no command of it now, but\n"+
			"its files are programs: bootstrap, build and test run them with your rights. Read them first: %s", s.url)
		if !s.trust {
			if !terminal() {
				return drop, errors.New("nothing is created: without a terminal, --UNSAFE-SECURITY-accept-template-url says that you trust the template")
			}
			if ok, err := confirm("Use this template?", false); err != nil || !ok {
				return drop, cmp.Or(err, errors.New("nothing is created"))
			}
		}
		s.from, s.projects = s.url, []string{""}
		s.files, drop, err = a.fetch(s)
		return drop, err
	}
	if s.template == "" {
		s.template = template.Names[0].Name
		if !s.defaults && len(template.Names) > 1 {
			if !terminal() {
				return drop, errors.New("name a template with --template, or take the default answers with --defaults")
			}
			var options []huh.Option[string]
			for _, t := range template.Names {
				options = append(options, huh.NewOption(t.Title, t.Name))
			}
			if err := question(huh.NewSelect[string]().Title("What do you want to start?").Options(options...).Value(&s.template)); err != nil {
				return drop, err
			}
		}
	}
	for _, t := range template.Names {
		if t.Name == s.template {
			if len(t.Projects) > 1 && s.workspace != nil && !*s.workspace {
				return drop, wrong("Invalid value for '--no-workspace': %s is two projects, which find each other in a workspace.", t.Name)
			}
			s.files, s.from, s.projects = template.Files, t.Name, t.Projects
			return drop, nil
		}
	}
	var known []string
	for _, t := range template.Names {
		known = append(known, t.Name)
	}
	return drop, wrong("Invalid value for '--template': '%s' is no template. There are %s.", s.template, strings.Join(known, ", "))
}

// fetch makes the files of a foreign template: a directory as it is, or a clone
// of a repository at its latest version.
func (a *app) fetch(s *start) (files fs.FS, drop func(), err error) {
	drop = func() {}
	info, err := os.Stat(s.url)
	local := err == nil && info.IsDir()
	open := func(dir string) (fs.FS, func(), error) {
		root, err := os.OpenRoot(dir) // no link leads out of it
		if err != nil {
			return nil, drop, err
		}
		before := drop
		return root.FS(), func() { root.Close(); before() }, nil
	}
	if local && s.ref == "" {
		return open(s.url)
	}
	dir, err := os.MkdirTemp("", "tealgokit-")
	if err != nil {
		return nil, drop, err
	}
	drop = func() { os.RemoveAll(dir) }
	git := func(args ...string) (string, error) {
		c := gitCommand(append([]string{"-C", dir}, args...)...)
		c.Stdin, c.Stderr = os.Stdin, a.err
		out, err := c.Output()
		return string(out), err
	}
	url := s.url
	if local {
		if url, err = filepath.Abs(url); err != nil {
			return nil, drop, err
		}
	}
	if _, err := git("clone", "--quiet", "--", url, "."); err != nil {
		return nil, drop, fmt.Errorf("cannot clone %s: %w", s.url, err)
	}
	ref := s.ref
	if ref == "" {
		list, err := git("tag", "--list")
		if err != nil {
			return nil, drop, err
		}
		for tag := range strings.FieldsSeq(list) {
			v := "v" + strings.TrimPrefix(tag, "v")
			if semver.IsValid(v) && semver.Prerelease(v) == "" && (ref == "" || semver.Compare(v, "v"+strings.TrimPrefix(ref, "v")) > 0) {
				ref = tag
			}
		}
	}
	if ref != "" {
		if _, err := git("checkout", "--quiet", "--detach", ref, "--"); err != nil {
			return nil, drop, fmt.Errorf("%s has no %s: %w", s.url, ref, err)
		}
	}
	return open(dir)
}

var validName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)

// choosePlace finds the name and the directory.
func (a *app) choosePlace(s *start) error {
	here, err := os.Getwd()
	if err != nil {
		return err
	}
	if s.name == "" {
		if !terminal() {
			return errors.New("name the project with --name, \".\" stands for this directory")
		}
		check := func(name string) error {
			if name != "." && !validName.MatchString(name) {
				return errors.New("letters, digits, dash, period and underscore, or \".\" for this directory")
			}
			return nil
		}
		if err := question(huh.NewInput().Title("Name of the project and its directory").Value(&s.name).Validate(check)); err != nil {
			return err
		}
	}
	if s.name != "." && !validName.MatchString(s.name) {
		return wrong("Invalid value for '--name': a name has letters, digits, dash, period and underscore, or is \".\" for this directory.")
	}
	if s.workspace == nil || *s.workspace {
		found, err := a.find(here)
		if err != nil {
			return err
		}
		if found.Found && found.Type != project.Workspace {
			if above, err := found.Above(); err != nil {
				return err
			} else if above != nil {
				found = above
			}
		}
		if found.Type == project.Workspace {
			members, err := found.Members()
			if err != nil {
				return err
			}
			s.around, s.beside = found, members
			// A client comes to the contracts that are there.
			if len(s.projects) > 1 && s.url == "" && slices.ContainsFunc(members, isContract) {
				s.projects = slices.DeleteFunc(slices.Clone(s.projects), func(kind string) bool { return kind == project.Contract })
				if !slices.ContainsFunc(members, func(p *project.Project) bool { return exists(filepath.Join(p.Dir, "testdata", "savings.go")) }) {
					a.note("Warning: the template %s is written for the contract savings of the template contract, and no project here has it. Change its code and its test to your contracts", s.template)
				}
			}
			if s.name == "." {
				return wrong("Invalid value for '--name': this directory is in the workspace %s. Give the project a name.", found.Dir)
			}
			s.dir = filepath.Join(found.Dir, filepath.FromSlash(found.Projects), s.name)
		}
	}
	if s.around == nil {
		s.dir = filepath.Join(here, s.name)
		if s.name == "." {
			if s.name = filepath.Base(here); s.name == string(filepath.Separator) {
				return wrong("Invalid value for '--name': this directory has no name.")
			}
		}
	}
	single := s.around == nil && s.workspace != nil && !*s.workspace
	if single && len(s.projects) > 1 {
		return wrong("The template %s has %d projects, so it needs a workspace.", s.template, len(s.projects))
	}
	if info, err := os.Stat(s.dir); err == nil && (!info.IsDir() || s.around != nil) {
		return wrong("Invalid value for '--name': %s exists.", build.Show(s.dir))
	}
	return nil
}

// render makes all files in memory, so that a mistake leaves nothing behind.
func (a *app) render(s *start) (*newFiles, error) {
	made := &newFiles{top: s.dir}
	add := func(kind, dir, name string, workspace bool) error {
		t, err := copier.Load(s.files)
		if err != nil {
			return fmt.Errorf("%s: %w", s.from, err)
		}
		given := map[string]string{"use_workspace": fmt.Sprint(workspace)}
		for name, value := range s.answers {
			given[name] = value
		}
		if _, set := given["project_name"]; !set || len(s.projects) > 1 {
			given["project_name"] = name
		}
		if kind != "" {
			given["template"] = kind
		}
		if err := clone(t, given); err != nil {
			return err
		}
		for _, q := range t.Questions {
			s.asked[q.Name] = true
		}
		answers, err := t.Answer(given, s.ask)
		if err != nil {
			return err
		}
		if path, ok := answers["tealgo_path"].(string); ok {
			s.answers["tealgo_path"] = path // asked once for all projects
		}
		files, err := t.Render(answers)
		if err != nil {
			return fmt.Errorf("%s: %w", s.from, err)
		}
		for _, f := range files {
			made.list = append(made.list, newFile{filepath.Join(dir, filepath.FromSlash(f.Name)), f})
		}
		return nil
	}
	projects := s.dir
	switch {
	case s.around != nil:
		projects = filepath.Dir(s.dir)
		made.top = s.around.Dir
	case s.workspace == nil || *s.workspace:
		foreign := s.files
		s.files = template.Files
		err := add(template.Workspace, s.dir, s.name, false)
		s.files = foreign
		if err != nil {
			return nil, err
		}
		s.around = &project.Project{Dir: s.dir, Projects: "projects"}
		projects = filepath.Join(s.dir, "projects")
	default:
		if err := add(s.projects[0], s.dir, s.name, false); err != nil {
			return nil, err
		}
		s.made = []string{s.dir}
		return made, made.check()
	}
	for _, kind := range s.projects {
		name := s.name
		if len(s.projects) > 1 {
			name += "-" + kind
		}
		dir := filepath.Join(projects, name)
		if _, err := os.Lstat(dir); err == nil {
			return nil, wrong("Invalid value for '--name': %s exists.", build.Show(dir))
		}
		if err := add(kind, dir, name, true); err != nil {
			return nil, err
		}
		s.made = append(s.made, dir)
	}
	a.hoist(s, made)
	if err := made.folders(s); err != nil {
		return nil, err
	}
	if err := a.order(s, made); err != nil {
		return nil, err
	}
	return made, made.check()
}

// ask gets the answer to a question of the template.
func (s *start) ask(q *copier.Question, start any, check func(any) error) (any, error) {
	if start != nil && (s.defaults || !terminal()) {
		return start, nil
	}
	if !terminal() {
		return nil, fmt.Errorf("%s. Answer it with -a %s VALUE", cmp.Or(q.Help, "it has no default"), q.Name)
	}
	title := cmp.Or(q.Help, q.Name)
	if q.Type == "bool" {
		yes, _ := start.(bool)
		return confirm(title, yes)
	}
	if len(q.Choices) > 0 {
		var options []huh.Option[any]
		for _, c := range q.Choices {
			options = append(options, huh.NewOption(c.Label, c.Value))
		}
		err := question(huh.NewSelect[any]().Title(title).Options(options...).Value(&start))
		return start, err
	}
	text := ""
	if start != nil {
		text = fmt.Sprint(start)
	}
	var value any
	err := question(huh.NewInput().Title(title).Placeholder(q.Placeholder).Value(&text).Validate(func(text string) (err error) {
		if value, err = q.Cast(text); err == nil {
			err = check(value)
		}
		if err == nil && q.Name == "tealgo_path" && !isClone(text) {
			err = errors.New("that is no clone of TealGo")
		}
		return err
	}))
	return value, err
}

// clone fills in the clone of TealGo that go.mod needs until there is a release:
// the answer, or else TEALGO_REPO, or else the clone that this program was built
// in.
func clone(t *copier.Template, given map[string]string) error {
	if !slices.ContainsFunc(t.Questions, func(q *copier.Question) bool { return q.Name == "tealgo_path" }) {
		return nil
	}
	path, said := given["tealgo_path"]
	if !said {
		path = os.Getenv("TEALGO_REPO")
	}
	if path == "" && !said {
		_, file, _, _ := runtime.Caller(0)
		path = filepath.Join(filepath.Dir(file), "../../..")
		if !isClone(path) {
			return nil // the question remains
		}
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if !isClone(path) {
		return fmt.Errorf("tealgo_path: %s is no clone of TealGo", path)
	}
	given["tealgo_path"] = filepath.ToSlash(path)
	if _, said := given["tealgo_commit"]; !said {
		if at := public(path, builtFrom()); at != "" {
			given["tealgo_commit"] = at
		}
	}
	return nil
}

// builtFrom is the commit of this program, or empty.
func builtFrom() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	at := slices.IndexFunc(info.Settings, func(s debug.BuildSetting) bool { return s.Key == "vcs.revision" })
	if at < 0 {
		return ""
	}
	return info.Settings[at].Value
}

var published = regexp.MustCompile(`^(https://|ssh://git@|git@)github\.com[:/]AlgoNode/tealgo(\.git)?/?$`)

// public returns a commit if the clone knows it from the repository that the
// workflows use. No other one can be fetched there.
func public(clone, commit string) string {
	git := func(args ...string) []string {
		out, _ := gitCommand(append([]string{"-C", clone}, args...)...).Output()
		return strings.Fields(string(out))
	}
	if commit == "" {
		return ""
	}
	for _, remote := range git("remote") {
		if at := git("remote", "get-url", "--", remote); len(at) == 1 && published.MatchString(at[0]) &&
			len(git("for-each-ref", "--count=1", "--format=%(refname)", "--contains", commit, "refs/remotes/"+remote+"/")) > 0 {
			return commit
		}
	}
	return ""
}

func isClone(dir string) bool {
	text, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	first, _, _ := strings.Cut(string(text), "\n")
	return err == nil && strings.TrimSpace(first) == "module github.com/AlgoNode/tealgo"
}

type newFile struct {
	path string
	copier.File
}

// newFiles is what init will write. Nothing outside of top changes.
type newFiles struct {
	top  string
	list []newFile
	old  map[string][]byte // changed files of a workspace, with their new text
}

// hoist moves .github to the top of the workspace, because GitHub looks only
// there. A file that exists there stays, and the new one stays in its project.
func (a *app) hoist(s *start, made *newFiles) {
	for i, f := range made.list {
		for _, dir := range s.made {
			in, err := filepath.Rel(dir, f.path)
			if err != nil || !strings.HasPrefix(filepath.ToSlash(in), ".github/") {
				continue
			}
			to := filepath.Join(s.around.Dir, in)
			taken := slices.ContainsFunc(made.list, func(f newFile) bool { return f.path == to })
			if _, err := os.Lstat(to); err == nil || taken {
				a.note("%s exists, so the one of the new project stays in %s, where GitHub does not see it", build.Show(to), build.Show(dir))
				continue
			}
			made.list[i].path = to
		}
	}
}

// folders adds the new projects to the workspace files of VS Code that AlgoKit
// makes, which list the projects.
func (n *newFiles) folders(s *start) error {
	names, err := fs.Glob(os.DirFS(s.around.Dir), "*.code-workspace")
	for _, name := range names {
		name = filepath.Join(s.around.Dir, name)
		data, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		v, err := hujson.Parse(data)
		if err != nil || v.Find("/folders") == nil {
			continue // it is not in our way
		}
		for _, dir := range s.made {
			in, err := filepath.Rel(s.around.Dir, dir)
			if err != nil {
				return err
			}
			patch := fmt.Sprintf(`[{"op": "add", "path": "/folders/-", "value": {"path": %q}}]`, filepath.ToSlash(in))
			if err := v.Patch([]byte(patch)); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
		if n.old == nil {
			n.old = map[string][]byte{}
		}
		n.old[name] = v.Pack()
	}
	return err
}

func isContract(p *project.Project) bool { return p.Type == project.Contract }

// order names all contract projects in project.run.build of the workspace,
// before others that are there. So their builds exist before clients need them.
func (a *app) order(s *start, made *newFiles) error {
	all := slices.Clone(s.beside)
	at := -1 // of the workspace file, if it is new
	file := filepath.Join(s.around.Dir, project.Name)
	for i, f := range made.list {
		if f.path == file {
			at = i
		} else if dir := filepath.Dir(f.path); filepath.Base(f.path) == project.Name && slices.Contains(s.made, dir) {
			p, err := project.Parse(dir, f.Data)
			if err != nil {
				return err
			}
			all = append(all, p)
		}
	}
	var text []byte
	var err error
	if at >= 0 {
		text = made.list[at].Data
	} else if text, err = os.ReadFile(file); err != nil {
		return err
	}
	w, err := project.Parse(s.around.Dir, text)
	if err != nil {
		return err
	}
	order, given := w.Order["build"]
	clients := slices.ContainsFunc(all, func(p *project.Project) bool { return !isContract(p) })
	if !given && !clients || w.Run["build"] != nil {
		return nil
	}
	other := func(name string) bool {
		return slices.ContainsFunc(all, func(p *project.Project) bool { return p.Name == name && !isContract(p) })
	}
	old := len(order)
	for _, p := range all {
		if !isContract(p) || p.Name == "" || slices.Contains(order, p.Name) {
			continue
		}
		to := slices.IndexFunc(order, other)
		if to < 0 {
			to = len(order)
		}
		order = slices.Insert(order, to, p.Name)
	}
	if len(order) == old {
		return nil
	}
	list, err := json.Marshal(order)
	if err != nil {
		return err
	}
	text, err = setOrder(text, string(list))
	if err == nil {
		if w, err = project.Parse(w.Dir, text); err == nil && !slices.Equal(w.Order["build"], order) {
			err = errors.New("the order did not change")
		}
	}
	if err != nil {
		a.note("Warning: the contracts have to be built before their clients. Write build = %s under [project.run] in %s (%v)", list, build.Show(file), err)
		return nil
	}
	if at >= 0 {
		made.list[at].Data = text
		return nil
	}
	if made.old == nil {
		made.old = map[string][]byte{}
	}
	made.old[file] = text
	return nil
}

// setOrder writes project.run.build and keeps the comments of the file.
func setOrder(text []byte, list string) ([]byte, error) {
	value, err := parser.ParseValue(list)
	if err != nil {
		return nil, err
	}
	doc, err := tomledit.Parse(bytes.NewReader(text))
	if err != nil {
		return nil, err
	}
	if e := doc.First("project", "run", "build"); e != nil && e.IsMapping() {
		value.Trailer = e.Value.Trailer
		e.Value = value
	} else {
		entry := &parser.KeyValue{Name: parser.Key{"build"}, Value: value}
		name := parser.Key{"project", "run"}
		if run := doc.First(name...); run != nil && run.IsSection() {
			run.Items = append(run.Items, entry)
		} else if !doc.Scan(func(key parser.Key, _ *tomledit.Entry) bool { return !name.IsPrefixOf(key) }) {
			return nil, errors.New("project.run is no table of its own") // TOML allows no second one
		} else {
			doc.Sections = append(doc.Sections, &tomledit.Section{
				Heading: &parser.Heading{Name: name}, Items: []parser.Item{entry},
			})
		}
	}
	var out bytes.Buffer
	err = tomledit.Format(&out, doc)
	return out.Bytes(), err
}

// check names the files that are in the way. Nothing is written yet.
func (n *newFiles) check() error {
	var taken []string
	for name := range n.old {
		if err := files.Check(n.top, name); err != nil {
			return fmt.Errorf("nothing is created: %w", err)
		}
	}
	for _, f := range n.list {
		if err := files.Check(n.top, filepath.Dir(f.path)); err != nil {
			return fmt.Errorf("nothing is created: %w", err)
		}
		if _, err := os.Lstat(f.path); err == nil {
			taken = append(taken, build.Show(f.path))
		}
	}
	if more := len(taken) - 3; more > 0 {
		taken = append(taken[:3], fmt.Sprintf("and %d more", more))
	}
	if len(taken) > 0 {
		return fmt.Errorf("nothing is created, because no file is overwritten. In the way: %s", strings.Join(taken, ", "))
	}
	return nil
}

func (n *newFiles) write() (err error) {
	_, missing := os.Stat(n.top)
	if err := os.MkdirAll(n.top, 0o755); err != nil {
		return err
	}
	// Links that are in the directory already cannot lead out of it.
	root, err := os.OpenRoot(n.top)
	if err != nil {
		return err
	}
	defer root.Close()
	var done []string
	defer func() {
		if err == nil {
			return
		}
		for _, name := range done {
			root.Remove(name)
		}
		if missing != nil {
			os.RemoveAll(n.top)
		}
	}()
	for _, f := range n.list {
		name, err := filepath.Rel(n.top, f.path)
		if err != nil {
			return err
		}
		if err := root.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			return err
		}
		to, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, f.Mode)
		if err != nil {
			return err
		}
		done = append(done, name)
		_, err = to.Write(f.Data)
		if err := errors.Join(err, to.Close()); err != nil {
			return err
		}
	}
	for name, text := range n.old {
		if err := replace(name, text); err != nil {
			return err
		}
	}
	return nil
}

// wants takes an option, the default, or the answer of the user.
func (s *start) wants(option *bool, title string, normal bool) (bool, error) {
	if option != nil {
		return *option, nil
	}
	if s.defaults || !terminal() {
		return normal, nil
	}
	return confirm(title, normal)
}

// finish does what comes after the files: bootstrap, Git and the editor.
func (a *app) finish(s *start, made *newFiles) error {
	var failed error
	install, foreign := "Install what the project needs?", s.url != ""
	if foreign {
		install = "Install what the project needs? That can run programs of the template with your rights, so read its files first."
	}
	if yes, err := s.wants(s.bootstrap, install, !foreign); err != nil {
		return err
	} else if !yes && foreign && s.bootstrap == nil {
		a.note("Nothing was installed, because that can run programs of the template. Read its files, then run tealgokit project bootstrap all in %s", build.Show(s.made[0]))
	} else if yes {
		b := &bootstrapping{ci: !terminal() || os.Getenv("CI") != ""}
		for _, dir := range s.made {
			if err := a.bootstrapAll(b, dir); err != nil {
				failed = fmt.Errorf("the project is there, but not all that it needs. Try tealgokit project bootstrap all in %s: %w", build.Show(dir), err)
			}
		}
	}
	// Several projects in a new workspace start at its README. In one that is
	// there s.dir is no directory then.
	top, open := s.dir, s.dir
	if len(s.made) == 1 || s.around.Found {
		top = s.made[0]
	}
	if !exists(open) {
		open = made.top
	}
	if s.git == nil || *s.git {
		if err := a.repository(s, made); err != nil {
			return errors.Join(failed, err)
		}
	}
	if code, err := exec.LookPath("code"); err == nil && (s.ide != nil && *s.ide || s.ide == nil && !s.defaults && terminal()) {
		if yes, err := s.wants(s.ide, "Open VS Code?", true); err != nil {
			return errors.Join(failed, err)
		} else if yes {
			if err := exec.Command(code, open).Run(); err != nil {
				a.note("VS Code did not start: %v", err)
			}
		}
	}
	fmt.Fprintf(a.out, "Next: cd %s and read README.md\n", build.Show(top))
	return failed
}

// gitCommand calls Git so that it runs no program that a repository names: no hook
// and no monitor of files. Git for Windows knows /dev/null too.
func gitCommand(args ...string) *exec.Cmd {
	return exec.Command("git", append([]string{"-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false"}, args...)...)
}

// repository makes a Git repository with one commit, unless there is one.
func (a *app) repository(s *start, made *newFiles) error {
	git := func(args ...string) error {
		c := gitCommand(args...)
		c.Dir = made.top
		out, err := c.CombinedOutput()
		if err != nil {
			first, _, _ := strings.Cut(string(out), "\n")
			return fmt.Errorf("git %s: %s", args[0], cmp.Or(first, err.Error()))
		}
		return nil
	}
	if _, err := exec.LookPath("git"); err != nil {
		a.note("Warning: there is no git, so there is no repository")
		return nil
	}
	if git("rev-parse", "--git-dir") == nil {
		if s.git != nil {
			a.note("Warning: this is in a Git repository already, so there is no new one")
		}
		return nil
	}
	if yes, err := s.wants(s.git, "Create a Git repository with a first commit?", true); err != nil || !yes {
		return err
	}
	// Only what is new here. The directory can have other files, even secrets.
	add := []string{"add", "--"}
	for _, f := range made.list {
		name, err := filepath.Rel(made.top, f.path)
		if err != nil {
			return err
		}
		if name, _, _ = strings.Cut(filepath.ToSlash(name), "/"); !slices.Contains(add[2:], name) {
			add = append(add, name)
		}
	}
	err := git("init")
	if err == nil {
		err = git(add...)
	}
	if err == nil {
		err = git("commit", "--message", "Start with the template "+s.from+" of tealgokit")
	}
	if err != nil {
		a.note("Warning: there is no first commit yet. %v", err)
		return nil
	}
	fmt.Fprintln(a.out, "Made the first commit")
	return nil
}
