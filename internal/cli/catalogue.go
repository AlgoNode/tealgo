package cli

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/AlgoNode/tealgo/compiler"
)

// Names of the two lists of a catalogue.
const (
	indexFile   = "interfaces.tsv"
	skippedFile = "skipped.tsv"
)

// found is one distinct ARC-56 file and the places that have it.
type found struct {
	places []string // below the source, with slashes
	remote *compiler.Remote
	err    error
}

// Catalogue writes a package for every distinct interface of the ARC-56 files
// below a directory, such as a clone of a registry, and a list to pick from.
// The destination must not exist, and appears only when it is complete.
func Catalogue(source, dir string, notes io.Writer) error {
	if _, err := os.Lstat(dir); err == nil {
		return fmt.Errorf("%s exists already", dir)
	}
	files, err := distinctFiles(source)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("%s has no *.arc56.json files", source)
	}

	type entry struct {
		*found
		at string
	}
	var entries []*entry
	same := map[string]*entry{} // by the declarations, without the comment above them
	taken := map[string]bool{}  // in lower case, for file systems that ignore it
	var skipped []*found
	methods, omitted := 0, 0
	out := map[string][]byte{}
	for _, f := range files {
		if f.err != nil {
			skipped = append(skipped, f)
			continue
		}
		_, declarations, _ := bytes.Cut(f.remote.Source, []byte("\npackage "))
		if e := same[string(declarations)]; e != nil {
			e.places = append(e.places, f.places...)
			continue
		}
		base := path.Join(folder(path.Dir(f.places[0])), f.remote.Package)
		at := base
		for n := 2; taken[strings.ToLower(at)]; n++ {
			at = base + strconv.Itoa(n)
		}
		taken[strings.ToLower(at)] = true
		e := &entry{f, at}
		same[string(declarations)] = e
		entries = append(entries, e)
		methods, omitted = methods+len(f.remote.Methods), omitted+len(f.remote.Omitted)
		out[path.Join(at, f.remote.Package+".go")] = f.remote.Source
	}

	var index, rest strings.Builder
	row := func(out *strings.Builder, cells ...string) {
		for i, c := range cells {
			cells[i] = strings.Map(func(r rune) rune {
				if r < ' ' || r == 0x7f {
					return ' '
				}
				return r
			}, c)
		}
		out.WriteString(strings.Join(cells, "\t") + "\n")
	}
	row(&index, "directory", "contract", "standards", "methods", "left out", "files", "signatures", "places")
	for _, e := range entries {
		row(&index, e.at, e.remote.Contract, strings.Join(e.remote.Standards, " "), strconv.Itoa(len(e.remote.Methods)),
			strconv.Itoa(len(e.remote.Omitted)), strconv.Itoa(len(e.places)), strings.Join(e.remote.Methods, " "), strings.Join(e.places, " "))
	}
	row(&rest, "reason", "places")
	for _, f := range skipped {
		row(&rest, f.err.Error(), strings.Join(f.places, " "))
	}
	out[indexFile], out[skippedFile] = []byte(index.String()), []byte(rest.String())
	if err := Publish(source, dir, out); err != nil {
		return err
	}
	fmt.Fprintf(notes, "%d interfaces with %d methods from %d distinct files, %d methods left out, %d files skipped\n",
		len(entries), methods, len(files), omitted, len(skipped))
	return nil
}

// distinctFiles reads all files and translates each distinct one, in the order
// of their first places. Links are not followed.
func distinctFiles(source string) ([]*found, error) {
	var all []*found
	seen := map[[32]byte]*found{}
	work := make(chan func())
	var workers sync.WaitGroup
	for range max(1, runtime.GOMAXPROCS(0)-1) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for f := range work {
				f()
			}
		}()
	}
	err := filepath.WalkDir(source, func(name string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || !strings.HasSuffix(name, ".arc56.json") {
			return err
		}
		place, err := filepath.Rel(source, name)
		if err != nil {
			return err
		}
		place = filepath.ToSlash(place)
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Size() > compiler.MaxInterfaceFile {
			all = append(all, &found{places: []string{place}, err: errors.New("the file is too long")})
			return nil
		}
		data, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		if f := seen[sum]; f != nil {
			f.places = append(f.places, place)
			return nil
		}
		f := &found{places: []string{place}}
		seen[sum], all = f, append(all, f)
		work <- func() { f.remote, f.err = compiler.Interface(data, compiler.InterfaceOptions{Source: place}) }
		return nil
	})
	close(work)
	workers.Wait()
	return all, err
}

// folder keeps the directories of a file as parts of an import path. The part
// that every client directory of the public registry repeats is left out.
func folder(dir string) string {
	parts := strings.Split(dir, "/")
	parts = slices.DeleteFunc(parts, func(p string) bool { return p == "." || p == "arc56" })
	for i, p := range parts {
		parts[i] = strings.Trim(strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_.", r) {
				return r
			}
			return '-'
		}, p), ".")
		if parts[i] == "" {
			parts[i] = "-"
		}
	}
	return path.Join(parts...)
}
