package command

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"go.yaml.in/yaml/v3"
	"golang.org/x/mod/sumdb/dirhash"

	"github.com/AlgoNode/tealgo/kit/internal/build"
	"github.com/AlgoNode/tealgo/kit/internal/client"
	"github.com/AlgoNode/tealgo/kit/internal/copier"
	"github.com/AlgoNode/tealgo/kit/internal/project"
)

// generateCommand has a command for each generator of the project file, so that
// the help and the shell know them.
func generateCommand(a *app) *cobra.Command {
	c := group("generate", "Generate typed clients and other code", a.clientCommand())
	here, err := os.Getwd()
	var p *project.Project
	if err == nil {
		p, err = project.Find(here)
	}
	if err != nil {
		c.Args = func(*cobra.Command, []string) error { return err }
		return c
	}
	var skipped []string
	for _, g := range p.Generate {
		switch {
		case g.Path == "":
			skipped = append(skipped, fmt.Sprintf("Warning: the generator %s is left out, its path in %s is no text", g.Name, project.Name))
		case !exists(p.Dir, filepath.FromSlash(g.Path)):
			skipped = append(skipped, fmt.Sprintf("Warning: the generator %s is left out, its path %s does not exist", g.Name, g.Path))
		case g.Name != "client":
			c.AddCommand(a.customCommand(p, g))
		}
	}
	warn := func() {
		for _, text := range skipped {
			a.note("%s", text)
		}
	}
	args, help := c.Args, c.HelpFunc()
	c.Args = func(c *cobra.Command, all []string) error {
		if len(all) > 0 {
			warn()
		}
		return args(c, all)
	}
	c.SetHelpFunc(func(at *cobra.Command, all []string) {
		if at == c {
			warn()
		}
		help(at, all)
	})
	return c
}

type clients struct {
	path, output, language, version string
	rest                            []string // for the generator
}

func (a *app) clientCommand() *cobra.Command {
	o := &clients{}
	c := &cobra.Command{
		Use: "client [flags] [PATH] [ARG]...", Short: "Generate typed clients for contracts",
		Long: "Generates typed clients with the generators of AlgoKit. PATH is a contract, a build, an ARC-32\n" +
			"or ARC-56 file, or a directory with any of them, by default the project. A contract without a\n" +
			"build is built first, and so is one that has changed since. Other options and arguments go to\n" +
			"the generator. With PATH and a language, --help shows its options too.",
		DisableFlagParsing: true, // some options are for the generator
	}
	f := c.Flags()
	f.StringVarP(&o.output, "output", "o", "", "file for the client. {contract_name} and {app_spec_dir} stand for the contract and the directory\n"+
		"of its interface file. By default {contract_name}_client.py or {contract_name}Client.ts")
	f.StringVarP(&o.language, "language", "l", "", "language of the client: "+strings.Join(client.Languages, ", ")+". By default the end of --output decides")
	f.StringVarP(&o.version, "version", "v", "", "version of the generator, by default the one of the project or the one that TealGo is tested with")
	c.RunE = func(c *cobra.Command, args []string) error {
		known, rest := split(f, args)
		if err := f.Parse(known); err != nil {
			return exit{exitUsage, err, true}
		}
		if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
			o.path, rest = rest[0], rest[1:]
		}
		o.rest = rest
		help, err := f.GetBool("help")
		if err != nil {
			return err
		}
		if o.language != "" && !slices.Contains(client.Languages, o.language) {
			return wrong("Invalid value for '--language': '%s' is not one of '%s'.", o.language, strings.Join(client.Languages, "', '"))
		}
		if i := slices.IndexFunc(client.Languages, func(l string) bool { return client.Extension(l) == filepath.Ext(o.output) }); o.language == "" && i >= 0 {
			o.language = client.Languages[i]
		}
		if help {
			if err := c.Help(); err != nil || o.language == "" || o.path == "" {
				return err
			}
			fmt.Fprintf(a.out, "\nThe generator:\n")
		}
		if o.language == "" && o.output != "" {
			return errors.New("the name of the output does not tell the language, so take --language")
		}
		if o.language == "" {
			return errors.New("the language is missing, so take --language or --output")
		}
		return a.clients(o, help)
	}
	return c
}

// split takes the options that a command knows out of a command line. All others
// belong to another program.
func split(flags *pflag.FlagSet, args []string) (known, rest []string) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return known, append(rest, args[i+1:]...)
		}
		var f *pflag.Flag
		name, _, whole := strings.Cut(arg, "=")
		if long, ok := strings.CutPrefix(name, "--"); ok {
			f = flags.Lookup(long)
		} else if len(arg) > 1 && arg[0] == '-' {
			f, whole = flags.ShorthandLookup(arg[1:2]), len(arg) > 2
		}
		if f == nil {
			rest = append(rest, arg)
			continue
		}
		known = append(known, arg)
		if !whole && f.NoOptDefVal == "" && i+1 < len(args) {
			i++
			known = append(known, args[i])
		}
	}
	return known, rest
}

func (a *app) clients(o *clients, help bool) error {
	p, _, err := a.project()
	if err != nil {
		return err
	}
	manager, err := a.manager(p, o.language)
	if err != nil {
		return err
	}
	g := client.Generator{Language: o.language, Version: o.version, Manager: manager, Dir: p.Dir, Out: a.err, Verbose: a.verbose}
	if help {
		g.Out = a.out
		return g.Help()
	}
	if o.path == "" {
		o.path = p.Dir
	}
	faces, failed, err := a.interfaces(o.path, true)
	if err != nil {
		return err
	}
	if len(faces) == 0 && failed == 0 {
		return errors.New("no interface files or contracts found")
	}
	type job struct {
		spec *client.Spec
		to   string
	}
	var jobs []job
	arc56 := map[string]bool{} // the clients that have one
	for _, f := range faces {
		path := f.path
		s, err := f.read()
		if errors.Is(err, client.ErrNoInterface) { // AlgoKit goes on too, with the exit code 0
			a.note("Warning: there is no client of %s: %v", build.Show(path), err)
			continue
		}
		if err != nil {
			return fmt.Errorf("%s: %w", build.Show(path), err)
		}
		to := s.Name(o.language)
		if o.output != "" {
			to = strings.NewReplacer("{contract_name}", s.Title(o.language), "{app_spec_dir}", s.Dir).Replace(o.output)
		}
		if to, err = filepath.Abs(to); err != nil {
			return err
		}
		if info, err := os.Stat(to); err == nil && info.IsDir() {
			a.note("Warning: there is no client of %s, because %s is a directory", build.Show(path), build.Show(to))
			continue
		}
		jobs = append(jobs, job{s, to})
		arc56[to] = arc56[to] || !s.ARC32
	}
	from := map[string]string{}
	for _, j := range jobs {
		if j.spec.ARC32 && arc56[j.to] {
			continue // as AlgoKit does
		}
		if err := linkOne(g, j.spec, j.to, from, o.rest...); err != nil {
			err = fmt.Errorf("%s: %w", build.Show(j.spec.Path), err)
			var program *exec.ExitError
			if errors.As(err, &program) && program.ExitCode() > 0 {
				return exit{code: program.ExitCode(), err: err}
			}
			return err
		}
		fmt.Fprintf(a.out, "%s: %s\n", build.Show(j.spec.Path), build.Show(j.to))
	}
	if failed > 0 {
		return fmt.Errorf("%d contracts failed. Build them with tealgokit compile if they need options or template values", failed)
	}
	return nil
}

// face is an interface file. Of a build that was compared with its source it has
// the files of the compiler, so that nothing in the directory counts.
type face struct {
	path  string
	files map[string][]byte
}

func (f face) read() (*client.Spec, error) {
	if f.files != nil {
		return client.Made(f.path, f.files)
	}
	return client.Read(f.path)
}

// interfaces finds the interface files for a path. It builds contracts again whose
// build is old or not what the compiler writes, with missing also those that have
// none, and says so.
func (a *app) interfaces(path string, missingToo bool) (faces []face, failed int, err error) {
	var sources []*build.Source
	if path, err = filepath.Abs(path); err != nil {
		return nil, 0, err
	}
	info, missing := os.Stat(path)
	if ext := filepath.Ext(path); missing == nil && !info.IsDir() && (ext == ".go" || ext == ".py") {
		sources, err = find([]string{path}, build.Where{})
	} else {
		sources, err = a.at(path)
	}
	if err != nil {
		return nil, 0, err
	}
	if !missingToo {
		sources = slices.DeleteFunc(sources, func(s *build.Source) bool { return !s.Built() })
	}
	known, target := map[string]bool{}, 0
	for _, r := range build.Fit(sources) {
		for _, note := range r.Notes {
			a.note("%s", note)
		}
		for _, f := range r.Vet {
			if r.Why != "" && !f.Hint {
				a.note("%v", f)
			}
		}
		if r.Err != nil {
			failed++
			a.note("%v", r.Err)
			continue
		}
		if r.Why == "" {
			a.note("%s: %s fits the source", r.Source.Show, build.Show(r.Dir))
		} else {
			a.note("%s: built %s, because %s", r.Source.Show, build.Show(r.Dir), r.Why)
			target = max(target, r.AVM)
		}
		if spec := filepath.Join(r.Dir, build.Interface); exists(spec) && !known[spec] { // a signature program has none
			known[spec] = true
			faces = append(faces, face{spec, r.Files})
		}
	}
	a.noteTarget(target)
	if len(sources) > 0 && (missing != nil || !info.IsDir()) {
		return faces, failed, nil
	}
	found := []string{path}
	if missing == nil && info.IsDir() {
		if found, err = client.Find(path); err != nil {
			return nil, failed, err
		}
	}
	for _, spec := range found {
		if known[spec] {
			continue
		}
		if s, err := client.Read(spec); err == nil && s.Build {
			a.note("%s: used as it is, because its source is not known here", build.Show(spec))
		}
		faces = append(faces, face{path: spec})
	}
	return faces, failed, nil
}

// at returns the contracts of the project around a path that are at the path or
// have their builds there.
func (a *app) at(path string) ([]*build.Source, error) {
	dir := path
	for info, err := os.Stat(dir); err != nil || !info.IsDir(); info, err = os.Stat(dir) {
		dir = filepath.Dir(dir)
	}
	p, err := a.find(dir)
	if err != nil || !p.Found && dir != path { // without a project it could be the whole disk
		return nil, err
	}
	members, err := p.Members()
	if err != nil {
		return nil, err
	}
	var roots []string
	for _, m := range members {
		if m == p || cmp.Or(m.Type, project.Contract) == project.Contract {
			roots = append(roots, m.Dir)
		}
	}
	sources, err := build.Find(roots, build.Where{})
	return build.At(path, sources), err
}

// customCommand runs a generator that the project names: a template of Copier
// that adds files to the project and can run commands.
func (a *app) customCommand(p *project.Project, g project.Generator) *cobra.Command {
	var given pairs
	var path string
	var force bool
	c := &cobra.Command{Use: g.Name, Short: g.Description, Args: noArgs}
	if c.Short == "" {
		c.Short = "A generator of this project"
	}
	f := c.Flags()
	f.VarP(&given, "answer", "a", "answer to a question of the generator, can be repeated")
	f.StringVarP(&path, "path", "p", g.Path, "directory of the generator")
	f.BoolVarP(&force, "force", "f", false, "run it without the question whether you trust it")
	c.RunE = func(*cobra.Command, []string) error {
		a.about(p)
		dir, own := path, true
		if f.Changed("path") {
			own = false
		} else {
			dir = filepath.Join(p.Dir, filepath.FromSlash(path))
		}
		if !exists(dir) {
			return wrong("Invalid value for '--path': Path '%s' does not exist.", path)
		}
		if !force {
			if ok, err := a.trust(dir, own); err != nil || !ok {
				return err
			}
		}
		if err := a.custom(p, dir, given); err != nil {
			return fmt.Errorf("%s: %w", g.Name, err)
		}
		fmt.Fprintf(a.out, "The generator %s is done\n", g.Name)
		return nil
	}
	return c
}

// trusted is the file with the generators of projects that may run without a
// question: the directory of each and the digest of its files at the yes. So a
// generator that changes, for example with a git pull, needs another yes.
type trusted struct {
	Generators map[string]string `toml:"generators"`

	path string
}

func loadTrusted() (*trusted, error) {
	config, err := configDir()
	if err != nil {
		return nil, err
	}
	all := &trusted{path: filepath.Join(config, "generators.toml")}
	if _, err := toml.DecodeFile(all.path, all); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s: %w", all.path, err)
	}
	if all.Generators == nil {
		all.Generators = map[string]string{}
	}
	return all, nil
}

func (t *trusted) add(dir, digest string) error {
	t.Generators[dir] = digest
	text, err := toml.Marshal(t)
	if err != nil {
		return err
	}
	return replace(t.path, text)
}

func (a *app) trust(dir string, own bool) (bool, error) {
	all, err := loadTrusted()
	if err != nil {
		return false, err
	}
	digest, err := dirhash.HashDir(dir, "", dirhash.Hash1)
	if err != nil {
		return false, err
	}
	if own && all.Generators[dir] == digest {
		return true, nil
	}
	a.note("Warning: nobody of TealGo has reviewed this generator. It is a program: it adds files to the project and can run\n"+
		"commands with your rights. Read it first: %s", build.Show(dir))
	if own && all.Generators[dir] != "" {
		a.note("It has changed since you said yes to it")
	}
	if !terminal() {
		return false, errors.New("nothing is generated: without a terminal, --force says that you trust the generator")
	}
	title := "Run this generator?"
	if own {
		title = "Run this generator, and later without this question as long as its files stay the same?"
	}
	ok, err := confirm(title, false)
	if err != nil || !ok {
		a.note("Nothing is generated")
		return false, err
	}
	if !own {
		return true, nil
	}
	return true, all.add(dir, digest)
}

// custom copies the files of a generator, none over another one, and then runs
// its commands.
func (a *app) custom(p *project.Project, dir string, given pairs) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	t, err := copier.LoadTrusted(root.FS())
	if err != nil {
		return err
	}
	if text, err := os.ReadFile(filepath.Join(p.Dir, ".algokit", ".copier-answers.yml")); err == nil {
		if err := yaml.Unmarshal(text, &t.Known); err != nil {
			return fmt.Errorf(".algokit/.copier-answers.yml: %w", err)
		}
	}
	answers := map[string]string{}
	for _, one := range given {
		answers[one[0]] = one[1]
	}
	isQuestion := func(name string) bool {
		return slices.ContainsFunc(t.Questions, func(q *copier.Question) bool { return q.Name == name })
	}
	for name, value := range answers {
		if !isQuestion(name) { // the templates of AlgoKit have such names
			a.note("note: %s is no question of this generator, its templates get the text %q", name, value)
			if t.Known == nil {
				t.Known = map[string]any{}
			}
			t.Known[name] = value
			delete(answers, name)
		}
	}
	if _, said := answers["python_path"]; !said && isQuestion("python_path") {
		answers["python_path"] = "no_system_python_available" // as AlgoKit says it
		for _, name := range []string{"python3", "python"} {
			if path, err := exec.LookPath(name); err == nil {
				answers["python_path"] = path
				break
			}
		}
	}
	all, err := t.Answer(answers, (&start{}).ask)
	if err != nil {
		return err
	}
	files, err := t.Render(all)
	if err != nil {
		return err
	}
	tasks, err := t.Tasks(all)
	if err != nil {
		return err
	}
	made := &newFiles{top: p.Dir}
	for _, f := range files {
		made.list = append(made.list, newFile{filepath.Join(p.Dir, filepath.FromSlash(f.Name)), f})
	}
	if err := made.check(); err != nil {
		return err
	}
	if err := made.write(); err != nil {
		return err
	}
	for _, f := range made.list {
		fmt.Fprintln(a.out, build.Show(f.path))
	}
	for _, c := range tasks {
		c.Dir, c.Stdin, c.Stdout, c.Stderr = p.Dir, os.Stdin, a.out, a.err
		if err := c.Run(); err != nil {
			return fmt.Errorf("%s: %w", strings.Join(c.Args, " "), err)
		}
	}
	return nil
}
