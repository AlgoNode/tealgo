package command

import (
	"bytes"
	"flag"
	"maps"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/pflag"
)

var update = flag.Bool("update", false, "write the list of AlgoKit and the table of the documents")

const (
	theirList  = "algokit.tsv"              // the commands of AlgoKit CLI, a line for each with its options
	tableFile  = "../../../docs/ALGOKIT.md" // has the table between two marks
	tableStart = "<!-- commands: go test ./internal/command -run AlgoKitTable -update writes all but the last column -->\n"
	tableEnd   = "<!-- end of commands -->\n"
)

var (
	childLine  = regexp.MustCompile(`^  ([a-z][a-z-]*)(  |$)`)
	optionLine = regexp.MustCompile(`^(?:│ *| {2,6})(-{1,2}[A-Za-z][\w-]*(?:(?:, | / | )-{1,2}[A-Za-z][\w-]*)*)(?: \S+){0,3}(?:\s{2}|\s*│?$)`)
	optionName = regexp.MustCompile(`-{1,2}[A-Za-z][\w-]*`)
)

// tree has the options of each command. An option is a list of its names.
type tree map[string][][]string

// walk reads the help of a command and of all below it. Click, cobra and the
// compilers of AlgoKit write it alike enough.
func (t tree) walk(help func(path []string) string, path ...string) {
	children := false
	options := [][]string{}
	var below []string
	for line := range strings.Lines(help(path)) {
		line = strings.TrimRight(line, "\n")
		if line != "" && line[0] != ' ' {
			children = line == "Commands:" || line == "Available Commands:"
		}
		if m := childLine.FindStringSubmatch(line); children && m != nil {
			below = append(below, m[1])
		} else if m := optionLine.FindStringSubmatch(line); !children && m != nil {
			if names := optionName.FindAllString(m[1], -1); !slices.Contains(names, "--help") {
				options = append(options, names)
			}
		}
	}
	t[strings.Join(path, " ")] = options
	for _, name := range below {
		t.walk(help, append(slices.Clone(path), name)...)
	}
}

func (t tree) String() string {
	var out strings.Builder
	out.WriteString("# The commands of AlgoKit CLI 2.10.2 and their options, from its --help. Do not edit:\n# ALGOKIT=$(which algokit) go test ./internal/command -run AlgoKitList -update\n")
	for _, name := range slices.Sorted(maps.Keys(t)) {
		out.WriteString("algokit" + strings.TrimRight(" "+name, " "))
		for _, names := range t[name] {
			out.WriteString("\t" + strings.Join(names, " "))
		}
		out.WriteString("\n")
	}
	return out.String()
}

// TestAlgoKitList asks the AlgoKit in ALGOKIT for its commands. compile python and
// typescript get their compilers from the network.
func TestAlgoKitList(t *testing.T) {
	algokit := os.Getenv("ALGOKIT")
	if algokit == "" {
		t.Skip("ALGOKIT is not set")
	}
	empty := t.TempDir()
	theirs := tree{}
	theirs.walk(func(path []string) string {
		c := exec.Command(algokit, append(append([]string{"--skip-version-check"}, path...), "--help")...)
		c.Dir, c.Env = empty, append(os.Environ(), "COLUMNS=250", "NO_COLOR=1")
		out, err := c.Output()
		if err != nil {
			t.Fatal(path, err)
		}
		return string(out)
	})
	if *update {
		if err := os.WriteFile(theirList, []byte(theirs.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if have, err := os.ReadFile(theirList); err != nil || string(have) != theirs.String() {
		t.Errorf("%s is not what AlgoKit says now, see -update: %v\n%s", theirList, err, theirs)
	}
}

// TestAlgoKitTable keeps the table of the documents complete: each command and
// each option of both programs is in it, and each difference has a reason.
func TestAlgoKitTable(t *testing.T) {
	text, err := os.ReadFile(theirList)
	if err != nil {
		t.Fatal(err)
	}
	theirs := tree{}
	for line := range strings.Lines(string(text)) {
		if strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(strings.TrimSpace(line), "\t")
		name, options := strings.TrimSpace(strings.TrimPrefix(f[0], "algokit")), [][]string{}
		for _, o := range f[1:] {
			options = append(options, strings.Fields(o))
		}
		theirs[name] = options
	}
	t.Chdir(t.TempDir()) // project run lists what a project has
	ours := tree{}
	ours.walk(func(path []string) string {
		var out, diag bytes.Buffer
		if code := Run(append(slices.Clone(path), "--help"), &out, &diag); code != 0 {
			t.Fatal(path, code, diag.String())
		}
		return out.String()
	})
	if len(theirs) < 50 || len(ours) < 50 {
		t.Fatalf("%d and %d commands", len(theirs), len(ours))
	}

	t.Chdir(here)
	document, err := os.ReadFile(tableFile)
	if err != nil {
		t.Fatal(err)
	}
	before, rest, ok := strings.Cut(string(document), tableStart)
	old, after, ends := strings.Cut(rest, tableEnd)
	if !ok || !ends {
		t.Fatal("no marks in", tableFile)
	}
	why := map[string]string{}
	for line := range strings.Lines(old) {
		if f := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|"); len(f) == 5 && strings.Contains(f[0], "`") {
			why[strings.Trim(f[0], " `")] = strings.TrimSpace(f[4])
		}
	}

	all := maps.Clone(theirs)
	maps.Copy(all, ours)
	var table strings.Builder
	table.WriteString("| Command | Result | Only in AlgoKit | Only in tealgokit | Difference and reason |\n|---|---|---|---|---|\n")
	for _, name := range slices.Sorted(maps.Keys(all)) {
		title := name
		if name == "" {
			title = "(no command)"
		}
		reason := why[title]
		delete(why, title)
		their, known := theirs[name]
		our, visible := ours[name]
		c, left, _ := (&app{out: &bytes.Buffer{}, err: &bytes.Buffer{}}).root().Find(strings.Fields(name))
		has := visible || c != nil && len(left) == 0 && name != "" // else another name of a command
		result, missing, more := "same", "", ""
		switch {
		case !has:
			result = "missing"
		case !known:
			result = "ours"
		default:
			flags := map[string]bool{} // also those that the help leaves out
			c.LocalFlags().VisitAll(func(f *pflag.Flag) {
				flags["--"+f.Name] = true
				if f.Shorthand != "" {
					flags["-"+f.Shorthand] = true
				}
			})
			for _, names := range our {
				for _, n := range names {
					flags[n] = true
				}
			}
			missing = list(their, func(n string) bool { return !flags[n] })
			their := slices.Concat(their...)
			more = list(our, func(n string) bool { return !slices.Contains(their, n) })
			if missing != "" || more != "" || reason != "" {
				result = "different"
			}
		}
		if result != "same" && reason == "" {
			t.Errorf("%s is %s and has no reason in the table of %s", title, result, tableFile)
		}
		table.WriteString("| `" + title + "` | " + result + " | " + missing + " | " + more + " | " + reason + " |\n")
	}
	for name := range why {
		t.Errorf("the table has %s, which neither program has", name)
	}
	if table.String() == old {
		return
	}
	if !*update {
		t.Errorf("the table of %s is old, see -update. It should be:\n%s", tableFile, &table)
	} else if err := os.WriteFile(tableFile, []byte(before+tableStart+table.String()+tableEnd+after), 0o644); err != nil {
		t.Fatal(err)
	}
}

// here is the directory of the package.
var here, _ = os.Getwd()

// list names the options with names for which want is true.
func list(options [][]string, want func(name string) bool) string {
	var all []string
	for _, names := range options {
		if left := slices.DeleteFunc(slices.Clone(names), func(n string) bool { return !want(n) }); len(left) > 0 {
			all = append(all, "`"+strings.Join(left, "`, `")+"`")
		}
	}
	return strings.Join(all, ", ")
}
