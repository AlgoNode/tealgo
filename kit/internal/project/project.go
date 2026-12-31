// Package project reads .algokit.toml, the project file of AlgoKit.
package project

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// Name is the name of the project file.
const Name = ".algokit.toml"

// The types of a project that mean something here.
const (
	Workspace = "workspace"
	Contract  = "contract"
	Frontend  = "frontend"
	Backend   = "backend"
)

// Project is a directory with what its project file says.
type Project struct {
	Dir       string // absolute
	Found     bool   // whether there is a project file
	Type      string
	Name      string
	Projects  string // directory with the projects of a workspace
	Artifacts string // directory for builds, may be empty
	Run       map[string]*Command
	Order     map[string][]string // of a workspace: which projects run a command first
	Python    string              // package manager that the project wants, may be empty
	Script    string              // the same for JavaScript
	AlgoKit   string              // the oldest AlgoKit that the project wants
	Generate  []Generator         // custom generators in the order of the file
	Deploy    Deploy              // for every network
	Networks  map[string]Deploy   // what differs, by the name of the network
	Unused    []string            // keys of AlgoKit that nothing here reads
	Unknown   []string            // keys that AlgoKit does not have either
	Notice    string              // what to tell the user of a project file above the directory
}

// Command is an entry of project.run.
type Command struct {
	Commands    []string
	Dir         string
	EnvFile     string
	Description string
}

// Deploy is project.deploy or the table of one network in it. Command and Secrets
// are those of AlgoKit, the others are for tealgokit.
type Deploy struct {
	Command       string              `toml:"command"`
	Secrets       []string            `toml:"environment_secrets"`
	OnUpdate      string              `toml:"on_update"`
	OnSchemaBreak string              `toml:"on_schema_break"`
	Contracts     map[string]Settings `toml:"contracts"`
}

// Settings are how to deploy one contract. A call is a method with its arguments
// in one list.
type Settings struct {
	Version       string `toml:"version"`
	OnUpdate      string `toml:"on_update"`
	OnSchemaBreak string `toml:"on_schema_break"`
	Create        []any  `toml:"create"`
	Update        []any  `toml:"update"`
	Delete        []any  `toml:"delete"`
}

// Deployment joins what counts for a network. That of the network comes first.
// Its list of secrets replaces the other one, as in AlgoKit 2.10.2, although the
// page of AlgoKit says that it is added.
func (p *Project) Deployment(network string) Deploy {
	d, own := p.Deploy, p.Networks[network]
	d.Command = cmp.Or(own.Command, d.Command)
	d.OnUpdate, d.OnSchemaBreak = cmp.Or(own.OnUpdate, d.OnUpdate), cmp.Or(own.OnSchemaBreak, d.OnSchemaBreak)
	if own.Secrets != nil { // an empty list is an answer too
		d.Secrets = own.Secrets
	}
	general := d.Contracts
	d.Contracts = map[string]Settings{}
	for _, name := range slices.Concat(slices.Collect(maps.Keys(general)), slices.Collect(maps.Keys(own.Contracts))) {
		c, o := general[name], own.Contracts[name]
		c.Version, c.OnUpdate, c.OnSchemaBreak = cmp.Or(o.Version, c.Version), cmp.Or(o.OnUpdate, c.OnUpdate), cmp.Or(o.OnSchemaBreak, c.OnSchemaBreak)
		for _, call := range []struct {
			to  *[]any
			own []any
		}{{&c.Create, o.Create}, {&c.Update, o.Update}, {&c.Delete, o.Delete}} {
			if len(call.own) > 0 {
				*call.to = call.own
			}
		}
		d.Contracts[name] = c
	}
	return d
}

// Generator is an entry of generate.
type Generator struct {
	Name        string // of the command
	Path        string // from the directory of the project, or empty if it is no text
	Description string
}

// file has the keys of AlgoKit 2.10.2. What has the type any is only listed.
type file struct {
	AlgoKit struct {
		MinVersion string `toml:"min_version"`
	} `toml:"algokit"`
	Project struct {
		Type      string                    `toml:"type"`
		Name      string                    `toml:"name"`
		Projects  string                    `toml:"projects_root_path"`
		Artifacts string                    `toml:"artifacts"`
		Run       map[string]any            `toml:"run"`
		Deploy    map[string]toml.Primitive `toml:"deploy"`
	} `toml:"project"`
	Generate       map[string]any `toml:"generate"`
	Deploy         any            `toml:"deploy"`
	Bootstrap      any            `toml:"bootstrap"`
	PackageManager struct {
		Python string `toml:"python"`
		Script string `toml:"javascript"`
	} `toml:"package_manager"`
}

// Load reads the project file in a directory. Without one the project has only
// its directory. A file of another user is an error with ErrForeign.
func Load(dir string) (*Project, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	p := &Project{Dir: dir}
	path := filepath.Join(dir, Name)
	text, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return nil, err
	}
	if err := trust(dir); err != nil {
		return nil, err
	}
	return Parse(dir, text)
}

// Parse reads the text of the project file of a directory.
func Parse(dir string, text []byte) (*Project, error) {
	p, path := &Project{Dir: dir}, filepath.Join(dir, Name)
	var f file
	meta, err := toml.Decode(string(text), &f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	p.Found, p.AlgoKit = true, f.AlgoKit.MinVersion
	p.Type, p.Name, p.Projects, p.Artifacts = f.Project.Type, f.Project.Name, f.Project.Projects, f.Project.Artifacts
	p.Python, p.Script = f.PackageManager.Python, f.PackageManager.Script
	p.Run, p.Order = map[string]*Command{}, map[string][]string{}
	for name, entry := range f.Project.Run {
		if list, ok := entry.([]any); ok {
			p.Order[name], ok = texts(list)
			if !ok {
				return nil, fmt.Errorf("%s: project.run.%s: expected a table with commands or a list of projects", path, name)
			}
			continue
		}
		if p.Run[name], err = command(entry); err != nil {
			return nil, fmt.Errorf("%s: project.run.%s: %w", path, name, err)
		}
	}
	if err := p.deploy(meta, f.Project.Deploy); err != nil {
		return nil, fmt.Errorf("%s: project.deploy: %w", path, err)
	}
	for _, key := range meta.Keys() {
		if len(key) == 2 && key[0] == "generate" {
			table, _ := f.Generate[key[1]].(map[string]any)
			if path, given := table["path"]; given { // AlgoKit says nothing about an entry without one
				g := Generator{Name: strings.NewReplacer(" ", "-", "_", "-").Replace(strings.TrimSpace(key[1]))}
				g.Path, _ = path.(string)
				g.Description, _ = table["description"].(string)
				p.Generate = append(p.Generate, g)
			}
		}
		n := tables(key)
		if n == 0 || len(key) < n {
			continue
		}
		if name := key[:n].String(); !slices.Contains(p.Unused, name) {
			p.Unused = append(p.Unused, name)
		}
	}
	for _, key := range meta.Undecoded() {
		if key[0] != "generate" && tables(key) == 0 && !slices.Equal(key[:min(2, len(key))], toml.Key{"project", "run"}) {
			p.Unknown = append(p.Unknown, key.String())
		}
	}
	return p, nil
}

// tables returns how many parts of a key name a table of AlgoKit whose contents
// we leave alone, or zero.
func tables(key toml.Key) int {
	if key[0] == "deploy" || key[0] == "bootstrap" {
		return 1
	}
	return 0
}

// deploy reads project.deploy. A table in it is a network, except contracts.
func (p *Project) deploy(meta toml.MetaData, all map[string]toml.Primitive) error {
	p.Networks = map[string]Deploy{}
	general := map[string]any{
		"command": &p.Deploy.Command, "environment_secrets": &p.Deploy.Secrets, "contracts": &p.Deploy.Contracts,
		"on_update": &p.Deploy.OnUpdate, "on_schema_break": &p.Deploy.OnSchemaBreak,
	}
	for name, value := range all {
		if to := general[name]; to != nil {
			if err := meta.PrimitiveDecode(value, to); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			continue
		}
		if kind := meta.Type("project", "deploy", name); kind != "Hash" && kind != "" { // empty for a table that only has tables
			continue // it stays among the unknown keys
		}
		var one Deploy
		if err := meta.PrimitiveDecode(value, &one); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		p.Networks[name] = one
	}
	return nil
}

// command reads an entry of project.run.
func command(entry any) (*Command, error) {
	table, ok := entry.(map[string]any)
	if !ok {
		return nil, errors.New("expected a table with commands")
	}
	list, _ := table["commands"].([]any)
	c := &Command{}
	if c.Commands, ok = texts(list); !ok || len(list) == 0 {
		return nil, errors.New("commands is not a list of texts")
	}
	for key, to := range map[string]*string{"dir": &c.Dir, "env_file": &c.EnvFile, "description": &c.Description} {
		if value, given := table[key]; given {
			if *to, ok = value.(string); !ok {
				return nil, fmt.Errorf("%s is not a text", key)
			}
		}
	}
	return c, nil
}

func texts(list []any) (all []string, ok bool) {
	for _, one := range list {
		text, ok := one.(string)
		if !ok {
			return nil, false
		}
		all = append(all, text)
	}
	return all, true
}

// Find reads the nearest project file in a directory or above it, see above for
// where the search ends. Without one the project is the directory itself. A file
// of another user in the directory is an error, and above it only a Notice.
func Find(dir string) (*Project, error) {
	start, err := Load(dir)
	if err != nil || start.Found {
		return start, err
	}
	for at := above(start.Dir); at != ""; at = above(at) {
		p, err := Load(at)
		if errors.Is(err, ErrForeign) {
			start.Notice = notCounted(err)
			return start, nil
		}
		if err != nil {
			return nil, err
		}
		if p.Found {
			p.Notice = "The project file is " + p.File()
			return p, nil
		}
	}
	return start, nil
}

func notCounted(err error) string {
	return fmt.Sprintf("There is a project file above this directory, but it does not count: %v", err)
}

// Members returns the projects of a workspace by name of their directory, and
// any other project itself.
func (p *Project) Members() ([]*Project, error) {
	if p.Type != Workspace {
		return []*Project{p}, nil
	}
	if p.Projects == "" {
		return nil, fmt.Errorf("%s: a workspace needs project.projects_root_path", p.File())
	}
	root := filepath.Join(p.Dir, filepath.FromSlash(p.Projects))
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("%s: project.projects_root_path: %w", p.File(), err)
	}
	var all []*Project
	for _, e := range entries {
		dir := filepath.Join(root, e.Name())
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			continue
		}
		member, err := Load(dir)
		if err != nil {
			return nil, err
		}
		if member.Found {
			all = append(all, member)
		}
	}
	return all, nil
}

// Above returns the workspace that a project belongs to, or nil.
func (p *Project) Above() (*Project, error) {
	for at := above(p.Dir); at != ""; at = above(at) {
		w, err := Load(at)
		if errors.Is(err, ErrForeign) {
			p.Notice = notCounted(err)
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if w.Type != Workspace {
			continue
		}
		members, err := w.Members()
		if err == nil && slices.ContainsFunc(members, func(m *Project) bool { return m.Dir == p.Dir }) {
			w.Notice = "The project file of the workspace is " + w.File()
			return w, nil
		}
		return nil, err
	}
	return nil, nil
}

// Output is the directory for the builds of the project.
func (p *Project) Output() string {
	if p.Artifacts == "" {
		return filepath.Join(p.Dir, "artifacts")
	}
	if to := filepath.FromSlash(p.Artifacts); filepath.IsAbs(to) {
		return filepath.Clean(to)
	}
	return filepath.Join(p.Dir, filepath.FromSlash(p.Artifacts))
}

// File is the path of the project file.
func (p *Project) File() string { return filepath.Join(p.Dir, Name) }

// Title is the name of the project, or else that of its directory.
func (p *Project) Title() string {
	if p.Name != "" {
		return p.Name
	}
	return filepath.Base(p.Dir)
}
