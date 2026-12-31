package get

import (
	archive "archive/zip"
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
	"golang.org/x/mod/sumdb/dirhash"
	"golang.org/x/mod/zip"

	"github.com/AlgoNode/tealgo/compiler/front"
)

// What a repository can take at most. Everything in it comes from strangers.
var (
	maxTime     = 5 * time.Minute // for all of one get
	maxDownload = int64(256 << 20)
	maxTags     = int64(16 << 20) // of the answer of a repository, in bytes
	maxListed   = 50_000          // files of one version
	maxUnpacked = int64(256 << 20)
	maxFile     = int64(1 << 20) // of one file that is copied
	maxFiles    = 1_000          // files that are copied in one get
	maxCopied   = int64(16 << 20)
)

// transports are those that git may use, also after a redirect or a rewritten
// address. A list in this variable replaces the settings of the user.
const transports = "GIT_ALLOW_PROTOCOL=file:https:ssh"

// places are repositories whose address does not follow from the import path.
// tealgo.dev has no page that would name it.
var places = map[string]string{"tealgo.dev/x": "https://github.com/AlgoNode/tealgo-x"}

// hosts have their repositories at the first three elements of an import path.
var hosts = []string{"github.com", "gitlab.com", "bitbucket.org", "codeberg.org"}

// repository is one that packages come from.
type repository struct {
	root    string // import path of its top directory
	address string
	tags    []string
}

var remote = regexp.MustCompile(`^(https://|ssh://|\w[\w.-]*@\w[\w.-]*:)[^-]`)

// address checks the right side of -from. A directory needs no other form.
func address(text string) (string, error) {
	if strings.HasPrefix(text, "-") {
		return "", fmt.Errorf("%q is no repository", text)
	}
	if remote.MatchString(text) {
		return text, nil
	}
	if info, err := os.Stat(text); err == nil && info.IsDir() {
		return filepath.Abs(text)
	}
	return "", fmt.Errorf("%q is no address with https or ssh and no directory", text)
}

// locate finds the repository of a package from its import path alone.
func locate(pkg string, from map[string]string) (*repository, error) {
	for _, list := range []map[string]string{from, places} {
		for root := pkg; root != "."; root = path.Dir(root) {
			if list[root] != "" {
				return &repository{root: root, address: list[root]}, nil
			}
		}
	}
	if part := strings.SplitN(pkg, "/", 4); len(part) >= 3 && slices.Contains(hosts, part[0]) {
		root := path.Join(part[:3]...)
		return &repository{root: root, address: "https://" + root}, nil
	}
	return nil, fmt.Errorf("cannot tell the repository of %s, name it with -from MODULE=REPOSITORY", pkg)
}

// git runs one command of git. It gives the output to read, which can stop
// early, and returns the messages of git with an error.
func git(ctx context.Context, dir string, read func(io.Reader) error, args ...string) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	c := exec.CommandContext(ctx, "git", args...)
	c.Dir, c.WaitDelay = dir, time.Second
	c.Env = append(os.Environ(), transports)
	if os.Getenv("GIT_TERMINAL_PROMPT") == "" {
		c.Env = append(c.Env, "GIT_TERMINAL_PROMPT=0")
	}
	var said bytes.Buffer
	c.Stderr = &capped{&said, 4 << 10}
	pipe, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	if err := c.Start(); errors.Is(err, exec.ErrNotFound) {
		return errors.New("tealgo get needs git, which is not installed")
	} else if err != nil {
		return cmp.Or(context.Cause(ctx), err)
	}
	if err := read(pipe); err != nil {
		stop()
		c.Wait()
		return err
	}
	if err := c.Wait(); err != nil {
		if cause := context.Cause(ctx); cause != nil {
			return cause
		}
		return fmt.Errorf("git: %s", strings.Join(strings.Fields(strings.ToValidUTF8(said.String(), "?")+" "+err.Error()), " "))
	}
	return nil
}

// none is for a command without output.
func none(out io.Reader) error {
	_, err := io.Copy(io.Discard, out)
	return err
}

// capped drops what is over its limit.
type capped struct {
	*bytes.Buffer
	left int
}

func (c *capped) Write(b []byte) (int, error) {
	n := min(len(b), c.left)
	c.left -= n
	c.Buffer.Write(b[:n])
	return len(b), nil
}

// read asks the repository for its tags.
func (r *repository) read(ctx context.Context) error {
	var text []byte
	err := git(ctx, "", func(out io.Reader) (err error) {
		if text, err = io.ReadAll(io.LimitReader(out, maxTags+1)); int64(len(text)) > maxTags {
			err = errors.New("has too many tags")
		}
		return err
	}, "ls-remote", "--tags", "--refs", "--", r.address)
	if err != nil {
		return fmt.Errorf("cannot read %s: %w", r.address, err)
	}
	for line := range strings.Lines(string(text)) {
		if _, tag, ok := strings.Cut(strings.TrimSpace(line), "\trefs/tags/"); ok {
			r.tags = append(r.tags, tag)
		}
	}
	return nil
}

// release is one version of a module and the directory that it has in its
// repository.
type release struct {
	module.Version
	dir string
}

func (r release) tag() string { return path.Join(r.dir, r.Version.Version) }

// find looks for the module of a package as the go command does: the longest
// path with a fitting tag. An empty version is the latest one.
func (r *repository) find(pkg, version string) (release, error) {
	var other []string
	for mod := pkg; ; mod = path.Dir(mod) {
		base, major, ok := module.SplitPathVersion(mod)
		if !ok {
			base, major = mod, ""
		}
		dir := ""
		if len(base) > len(r.root) {
			dir = base[len(r.root)+1:]
		}
		var best string
		for _, tag := range r.tags {
			v := strings.TrimPrefix(strings.TrimPrefix(tag, dir), "/")
			if path.Join(dir, v) != tag || module.CanonicalVersion(v) != v || semver.Build(v) != "" || module.CheckPathMajor(v, major) != nil {
				continue
			}
			other = append(other, v)
			switch newer := semver.Compare(v, best) > 0; {
			case version != "":
				if v == version {
					best = v
				}
			case best == "" || (semver.Prerelease(best) != "") == (semver.Prerelease(v) != "") && newer || semver.Prerelease(best) != "" && semver.Prerelease(v) == "":
				best = v
			}
		}
		if best != "" {
			return release{module.Version{Path: mod, Version: best}, dir}, nil
		}
		if mod == r.root {
			break
		}
	}
	semver.Sort(other)
	what := "no version of " + pkg + ". A version is a tag such as v1.2.3, and from v2 on the path of the module ends in /v2"
	if version != "" {
		what = "no version " + version + " of " + pkg
	}
	if len(other) > 0 {
		what += ". It has " + strings.Join(other[max(0, len(other)-10):], ", ")
	}
	return release{}, fmt.Errorf("%s has %s", r.address, what)
}

// source is a version of a module that was fetched.
type source struct {
	release
	digest string // of its zip file, as in go.sum
	files  map[string]*archive.File
	sum    []front.Copy // the lines of its own SumFile
	io.Closer
}

// fetch gets one version. All files that it makes are below dir.
func (r *repository) fetch(ctx context.Context, at release, dir string) (*source, error) {
	dir, err := os.MkdirTemp(dir, "")
	if err != nil {
		return nil, err
	}
	s, err := r.fetched(ctx, at, dir)
	if err != nil {
		return nil, fmt.Errorf("%s@%s from %s: %w", at.Path, at.Version.Version, r.address, err)
	}
	return s, nil
}

func (r *repository) fetched(ctx context.Context, at release, dir string) (*source, error) {
	// There is never a working tree, so nothing in the repository can become a
	// file, a link or a hook here.
	if err := git(ctx, dir, none, "init", "--quiet", "--template="); err != nil {
		return nil, err
	}
	// As the go command does: no attribute of the repository changes its files.
	info := filepath.Join(dir, ".git", "info")
	if err := errors.Join(os.MkdirAll(info, 0o755), os.WriteFile(filepath.Join(info, "attributes"), []byte("* -export-subst -export-ignore\n"), 0o644)); err != nil {
		return nil, err
	}
	ref := "refs/tags/" + at.tag()
	limited, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	go watch(limited, stop, filepath.Join(dir, ".git"))
	if err := git(limited, dir, none, "fetch", "--quiet", "--depth=1", "--no-tags", "--no-recurse-submodules", "--no-auto-gc", "--", r.address, ref+":"+ref); err != nil {
		return nil, err
	}
	if err := cmp.Or(small(dir), count(ctx, dir, ref, at.dir)); err != nil {
		return nil, err
	}
	name := filepath.Join(dir, "module.zip")
	out, err := os.Create(name)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(zip.CreateFromVCS(out, at.Version, dir, ref, at.dir), out.Close()); err != nil {
		return nil, err
	}
	return open(at, name)
}

// watch stops a download that is too large.
func watch(ctx context.Context, stop context.CancelCauseFunc, dir string) {
	for ctx.Err() == nil {
		if err := small(dir); err != nil {
			stop(err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func small(dir string) error {
	var size int64
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				size += info.Size()
			}
		}
		return nil // git removes files too
	})
	if size > maxDownload {
		return fmt.Errorf("the download is larger than %d MiB", maxDownload>>20)
	}
	return nil
}

// count reads the list of files before anything is unpacked. A small repository
// can name the same directory again and again.
func count(ctx context.Context, dir, ref, below string) error {
	args := []string{"ls-tree", "-r", "-l", "-z", ref}
	if below != "" {
		args = append(args, "--", below+"/")
	}
	return git(ctx, dir, func(out io.Reader) error {
		in, size := bufio.NewScanner(out), int64(0)
		in.Split(func(data []byte, end bool) (int, []byte, error) {
			if i := bytes.IndexByte(data, 0); i >= 0 {
				return i + 1, data[:i], nil
			}
			return 0, nil, nil
		})
		for n := 1; in.Scan(); n++ {
			head, _, _ := strings.Cut(in.Text(), "\t")
			if f := strings.Fields(head); len(f) == 4 { // mode, type, object, size
				bytes, _ := strconv.ParseInt(f[3], 10, 64)
				size += bytes
			}
			if n > maxListed || size > maxUnpacked {
				return fmt.Errorf("it has more than %d files or %d MiB", maxListed, maxUnpacked>>20)
			}
		}
		return in.Err()
	}, args...)
}

// open reads the zip file of a module and checks what it is.
func open(at release, name string) (*source, error) {
	if _, err := zip.CheckZip(at.Version, name); err != nil {
		return nil, err
	}
	digest, err := dirhash.HashZip(name, dirhash.Hash1)
	if err != nil {
		return nil, err
	}
	z, err := archive.OpenReader(name)
	if err != nil {
		return nil, err
	}
	s := &source{release: at, digest: digest, files: map[string]*archive.File{}, Closer: z}
	for _, f := range z.File {
		if !strings.HasSuffix(f.Name, "/") {
			s.files[strings.TrimPrefix(f.Name, at.String()+"/")] = f
		}
	}
	if err := s.describe(); err != nil {
		z.Close()
		return nil, err
	}
	return s, nil
}

// describe reads what the module says about itself.
func (s *source) describe() error {
	text, err := s.text("go.mod")
	if err != nil {
		return err
	}
	if path := modfile.ModulePath(text); path != s.Path {
		return fmt.Errorf("its go.mod is that of %q", path)
	}
	if s.files[front.SumFile] == nil {
		return nil
	}
	if text, err = s.text(front.SumFile); err == nil {
		s.sum, err = front.ReadSum(text, "") // it can name a module in one of its directories
	}
	return err
}

// text reads one file of the module.
func (s *source) text(name string) ([]byte, error) {
	f := s.files[name]
	if f == nil {
		return nil, fmt.Errorf("it has no %s", name)
	}
	if !f.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", name)
	}
	in, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer in.Close()
	text, err := io.ReadAll(io.LimitReader(in, maxFile+1))
	if err == nil && int64(len(text)) > maxFile {
		err = fmt.Errorf("%s is larger than %d KiB", name, maxFile>>10)
	}
	return text, err
}
