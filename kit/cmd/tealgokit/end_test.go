//go:build unix

package main

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/mnemonic"
	"github.com/creack/pty"
)

// TestQuestionEnds ends tealgokit while a question is open: with the signals that
// end a program, and with a terminal that is gone, which gives no signal to a
// program that it does not belong to. Nothing may be done with the answer that
// was offered first.
func TestQuestionEnds(t *testing.T) {
	a := crypto.GenerateAccount()
	words, err := mnemonic.FromPrivateKey(a.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	type step struct{ sees, types string }
	for name, c := range map[string]struct {
		args  []string
		steps []step // the last one is the question that stays open
	}{
		"template":  {[]string{"init"}, []step{{sees: "What do you want to start?"}}},
		"name":      {[]string{"init", "--template", "contract"}, []step{{sees: "Name of the project"}}},
		"setting":   {[]string{"config", "py-package-manager"}, []step{{sees: "poetry"}}},
		"secret":    {[]string{"task", "wallet", "add", "other", "-m", "-a", a.Address.String()}, []step{{sees: "Mnemonic"}}},
		"consent":   {[]string{"task", "wallet", "remove", "mine"}, []step{{sees: "Remove the alias mine?"}}},
		"option":    {[]string{"task", "mint"}, []step{{sees: "Address or alias of the creator"}}},
		"variable":  {[]string{"project", "bootstrap", "env"}, []step{{sees: "Value for SOME_KEY"}}},
		"backup":    {[]string{"task", "wallet", "backup", "mine"}, []step{{sees: "Show the words of mine now?"}}},
		"page":      {[]string{"task", "wallet", "backup", "mine"}, []step{{"Show the words of mine now?", "y"}, {sees: "Press a key to remove them."}}},
		"codespace": {[]string{"localnet", "codespace", "-a", "24001", "-k", "24002", "-i", "28980"}, []step{{sees: "There is a Codespace of tealgokit already."}}},
	} {
		for _, end := range []string{"SIGTERM", "SIGHUP", "SIGINT", "closed", "gone"} {
			t.Run(name+"/"+end, func(t *testing.T) {
				t.Parallel()
				b := newBench(t, map[string]string{".algokit.toml": "[project]\nname = 'x'\n", ".env.template": "SOME_KEY=\n"})
				self, err := os.Executable()
				if err != nil {
					t.Fatal(err)
				}
				add := exec.Command(self, "task", "wallet", "add", "mine", "-m", "-a", a.Address.String())
				add.Dir, add.Env, add.Stdin = b.dir, b.env, strings.NewReader(words+"\n")
				if out, err := add.CombinedOutput(); err != nil {
					t.Fatal(err, string(out))
				}
				files := func() map[string]string {
					all := b.tree("../home")
					for name, text := range b.tree(".") {
						all["work/"+name] = text
					}
					keys, _ := os.ReadFile(filepath.Join(b.dir, "../keys.json"))
					all["keys"] = string(keys)
					return all
				}
				hub, bin := t.TempDir(), t.TempDir()
				if err := os.Symlink(self, filepath.Join(bin, "gh")); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(hub, "spaces"), []byte(`[{"name":"tealgokit-localnet_1-x7","displayName":"tealgokit-localnet_1","state":"Shutdown","repository":"github/codespaces-blank"}]`), 0o644); err != nil {
					t.Fatal(err)
				}
				before := files()
				p := exec.Command(self, c.args...)
				p.Dir = b.dir
				p.Env = append(b.env, "TERM=xterm", "FAKE="+hub, "PATH="+bin+":"+os.Getenv("PATH"))
				// A terminal that is not that of the session sends no SIGHUP.
				first, err := pty.StartWithAttrs(p, &pty.Winsize{Rows: 60, Cols: 200}, &syscall.SysProcAttr{Setsid: true, Setctty: end != "gone"})
				if err != nil {
					t.Fatal(err)
				}
				defer p.Process.Kill()
				// Close waits for a read that blocks, and then the terminal stays. A file
				// that does not block has no such read.
				fd, err := syscall.Dup(int(first.Fd()))
				if err != nil {
					t.Fatal(err)
				}
				first.Close()
				syscall.CloseOnExec(fd)
				if err := syscall.SetNonblock(fd, true); err != nil {
					t.Fatal(err)
				}
				screen := os.NewFile(uintptr(fd), "terminal")
				defer screen.Close()
				seen := make(chan string)
				go func() {
					defer close(seen)
					for part := make([]byte, 4096); ; {
						n, err := screen.Read(part)
						if err != nil {
							return
						}
						seen <- string(part[:n])
					}
				}()
				out, limit := "", time.After(60*time.Second)
				for _, s := range c.steps {
					for !strings.Contains(out, s.sees) {
						select {
						case part, ok := <-seen:
							if !ok {
								t.Fatalf("it ended without %q:\n%s", s.sees, out)
							}
							if out += part; strings.Contains(part, "\x1b[6n") {
								screen.WriteString("\x1b[1;1R")
							}
						case <-limit:
							t.Fatalf("no %q:\n%s", s.sees, out)
						}
					}
					time.Sleep(200 * time.Millisecond) // until it reads
					screen.WriteString(s.types)
				}
				if signal := map[string]syscall.Signal{"SIGTERM": syscall.SIGTERM, "SIGHUP": syscall.SIGHUP, "SIGINT": syscall.SIGINT}[end]; signal != 0 {
					p.Process.Signal(signal)
				} else {
					screen.Close()
				}
				rest := make(chan string)
				go func() {
					text := ""
					for part := range seen {
						text += part
					}
					rest <- text
				}()
				done := make(chan struct{})
				go func() { p.Wait(); close(done) }()
				select {
				case <-done:
				case <-time.After(20 * time.Second):
					p.Process.Kill()
					t.Fatal("it does not end")
				}
				if text := <-rest; p.ProcessState.ExitCode() != 1 {
					t.Errorf("%v, want the exit code 1:\n%s", p.ProcessState, text)
				}
				if !maps.Equal(before, files()) {
					t.Error("files have changed")
				}
				calls, _ := os.ReadFile(filepath.Join(hub, "gh"))
				if text := string(calls); strings.Contains(text, "ssh") || strings.Contains(text, "create") || strings.Contains(text, "delete") {
					t.Errorf("gh was called:\n%s", text)
				}
			})
		}
	}
}

// TestTypedWords types a mnemonic with each word that is the name of a key too.
// Letters that arrive together were taken for that key: home went to the start,
// and enter ended the question.
func TestTypedWords(t *testing.T) {
	for _, word := range []string{"home", "end", "left", "right", "enter", "space"} {
		t.Run(word, func(t *testing.T) {
			t.Parallel()
			s := &stage{bench: newBench(t, nil)}
			for {
				a := crypto.GenerateAccount()
				words, err := mnemonic.FromPrivateKey(a.PrivateKey)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(" "+words+" ", " "+word+" ") {
					continue
				}
				if code, out := s.screen([]answer{{"Mnemonic", typed(words + "\r")}}, "task", "wallet", "add", "typed", "-m", "-a", a.Address.String()); code != 0 {
					t.Error(code, out)
				}
				return
			}
		})
	}
}

// TestLineEnds ends tealgokit while it waits for a line of a pipe.
func TestLineEnds(t *testing.T) {
	for _, signal := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT} {
		b := newBench(t, nil)
		c := exec.Command(os.Args[0], "task", "wallet", "add", "x", "-m", "-a", crypto.GenerateAccount().Address.String())
		c.Dir, c.Env = b.dir, b.env
		if _, err := c.StdinPipe(); err != nil {
			t.Fatal(err)
		}
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		c.Process.Signal(signal)
		late := time.AfterFunc(20*time.Second, func() { c.Process.Kill() })
		if c.Wait(); !late.Stop() || c.ProcessState.ExitCode() != 1 {
			t.Errorf("%v: %v", signal, c.ProcessState)
		}
	}
}
