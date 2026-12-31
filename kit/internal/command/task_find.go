package command

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"

	"github.com/AlgoNode/tealgo/kit/internal/ipfs"
	"github.com/AlgoNode/tealgo/kit/internal/keys"
	"github.com/AlgoNode/tealgo/kit/internal/nfd"
	"github.com/AlgoNode/tealgo/kit/internal/txns"
	"github.com/AlgoNode/tealgo/kit/internal/vanity"
)

func algos(amount uint64) string { return txns.Algos(amount) }

func (a *app) nfdCommand() *cobra.Command {
	var form string
	c := &cobra.Command{
		Use: "nfd-lookup [flags] VALUE", Short: "Find the address of an NFD name, or the name of an address",
		Long: "Asks the public API of NFDomains, which knows the names of MainNet.",
		Args: exactly("VALUE"),
		RunE: func(_ *cobra.Command, args []string) error {
			if err := oneOf("'--output' / '-o'", form, "full", "tiny", "address"); err != nil {
				return err
			}
			ctx, stop := interruptible()
			defer stop()
			if form == "address" {
				text, err := nfd.Resolve(ctx, args[0])
				if err == nil {
					fmt.Fprintln(a.out, text)
				}
				return err
			}
			text, err := nfd.Lookup(ctx, args[0], form)
			if err != nil {
				return err
			}
			// JSON escapes no character that moves the cursor, so it is encoded again.
			var out bytes.Buffer
			if err := json.Indent(&out, text, "", "  "); err != nil {
				return err
			}
			for line := range strings.Lines(out.String()) {
				fmt.Fprintln(a.out, txns.Text(strings.TrimRight(line, "\n")))
			}
			return nil
		},
	}
	c.Flags().StringVarP(&form, "output", "o", "address", "`FORM`: address for only that or the name, or tiny or full for the JSON of the API")
	return c
}

// pinataEntry is the name of the JWT in the key store.
const pinataEntry = "pinata-jwt"

func pinataToken() (string, error) {
	token, err := keys.System.Get(pinataEntry)
	if errors.Is(err, keys.ErrNoKey) {
		return "", errors.New("you are not logged in. Please login using `tealgokit task ipfs login`")
	}
	return token, err
}

func (a *app) ipfsCommand() *cobra.Command {
	login := &cobra.Command{
		Use: "login [flags]", Short: "Store the JWT of your account at Pinata in the key store", Args: noArgs,
		RunE: func(*cobra.Command, []string) error {
			if _, err := pinataToken(); err == nil {
				a.note("You are already logged in. tealgokit task ipfs logout removes the JWT")
				return nil
			}
			a.note("An account and a JWT come from https://docs.pinata.cloud/quickstart. The JWT needs only the right to write files.")
			token, err := a.secret("JWT of Pinata")
			if err != nil {
				return err
			}
			if strings.Count(token, ".") != 2 || strings.ContainsAny(token, " \t\r\n") {
				return errors.New("this is no JWT. It has three parts with dots between them")
			}
			if err := keys.System.Set(pinataEntry, token); err != nil {
				return err
			}
			fmt.Fprintln(a.out, "Login successful")
			return nil
		},
	}
	logout := &cobra.Command{
		Use: "logout [flags]", Short: "Remove the JWT from the key store", Args: noArgs,
		RunE: func(*cobra.Command, []string) error {
			err := keys.System.Delete(pinataEntry)
			if errors.Is(err, keys.ErrNoKey) {
				a.note("Already logged out")
				return nil
			}
			if err == nil {
				fmt.Fprintln(a.out, "Logout successful")
			}
			return err
		},
	}
	var file, name string
	upload := &cobra.Command{
		Use: "upload [flags]", Short: "Upload a file of up to 100 MB, for everybody to get", Args: noArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if err := required(c, "file"); err != nil {
				return err
			}
			f, err := ipfs.Local(file)
			if errors.Is(err, os.ErrNotExist) {
				return wrong("Invalid value for '--file' / '-f': File '%s' does not exist.", file)
			} else if err != nil {
				return err
			}
			if name != "" {
				f.Name = name
			}
			token, err := pinataToken()
			if err != nil {
				return err
			}
			ctx, stop := interruptible()
			defer stop()
			s, err := ipfs.Upload(ctx, token, f)
			if err != nil {
				return err
			}
			if !s.Checked {
				a.note(ipfs.Unchecked, s.CID)
			}
			fmt.Fprintf(a.out, "File uploaded successfully!\nCID: %s\n", s.CID)
			return nil
		},
	}
	upload.Flags().StringVarP(&file, "file", "f", "", "`FILE` to upload [required]")
	upload.Flags().StringVarP(&name, "name", "n", "", "`NAME` in the list of files at Pinata")
	return group("ipfs", "Upload files to IPFS with your account at Pinata", login, logout, upload)
}

func (a *app) vanityCommand() *cobra.Command {
	var place, form, alias, file string
	var cores int
	var force bool
	c := &cobra.Command{
		Use: "vanity-address [flags] KEYWORD", Short: "Make an account whose address has a word in it",
		Long: "Tries new accounts until one has the KEYWORD, of the letters A to Z and the digits 2 to 7, in its\n" +
			"address. Each more letter takes 32 times as long. The key goes to the key store under an alias.\n" +
			"tealgokit task wallet backup shows its 25 words, so that you can write them down.",
		Args: exactly("KEYWORD"),
		RunE: func(_ *cobra.Command, args []string) error {
			if err := oneOf("'--match' / '-m'", place, vanity.Start, vanity.Anywhere, vanity.End); err != nil {
				return err
			}
			if err := oneOf("'--output' / '-o'", form, "stdout", "alias", "file"); err != nil {
				return err
			}
			if cores < 1 || cores > runtime.NumCPU() {
				return wrong("Invalid value for '--jobs' / '-j': this machine has 1 to %d cores.", runtime.NumCPU())
			}
			if form == "alias" && alias == "" {
				return errors.New("name an alias with --alias for the output alias")
			}
			if form == "file" && file == "" {
				return errors.New("name a file with --file-path for the output file")
			}
			return a.vanity(args[0], place, form, alias, file, cores, force)
		},
	}
	f := c.Flags()
	f.StringVarP(&place, "match", "m", vanity.Start, "`PLACE` of the word: start, anywhere, end")
	f.StringVarP(&form, "output", "o", "stdout", "`FORM`: stdout or file for the address as JSON, alias for only a message")
	f.StringVarP(&alias, "alias", "a", "", "`ALIAS` for the account, by default vanity- and the word")
	f.StringVar(&file, "file-path", "", "`FILE` for the address")
	f.BoolVarP(&force, "force", "f", false, "replace an alias without a question")
	f.IntVarP(&cores, "jobs", "j", runtime.GOMAXPROCS(0), "`NUMBER` of cores to use")
	return c
}

func (a *app) vanity(word, place, form, alias, file string, cores int, force bool) error {
	search, err := vanity.New(word, place)
	if err != nil {
		return err
	}
	ring, err := a.ring()
	if err != nil {
		return err
	}
	trial := alias
	if alias == "" {
		first := "vanity-" + word[:min(len(word), 30)]
		alias = first
		for i := 2; ; i++ {
			if _, err := ring.Find(alias); errors.Is(err, keys.ErrNoAccount) {
				break
			} else if err != nil {
				return err
			}
			alias = fmt.Sprintf("%s-%d", first, i)
		}
		trial = alias
	} else if one, err := a.alias(alias); err == nil {
		if err := a.consents(force, "--force", fmt.Sprintf("Alias %s exists, for %s. Replace it at the end?", alias, one.Address)+leaving(one)); err != nil {
			return err
		}
		force, trial = true, "vanity-search"
	}
	// A search can take days, so this first stores another key and removes it.
	if err := tryStore(ring, trial); err != nil {
		return err
	}
	ctx, stop := interruptible()
	defer stop()
	var tried atomic.Uint64
	start := time.Now()
	ctx, done := context.WithCancel(ctx)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		a.progress(ctx, search, cores, &tried, start)
	}()
	private, err := search.Run(ctx, cores, &tried)
	done()
	<-finished
	if err != nil {
		if errors.Is(err, context.Canceled) {
			err = errors.New("stopped, nothing was found and nothing is stored")
		}
		return err
	}
	key, err := keys.FromPrivate(private)
	if err != nil {
		return err
	}
	a.note("Found after %s and %d addresses", about(time.Since(start)), tried.Load())
	quiet := *a
	quiet.out = a.err
	if err := quiet.storeAlias(alias, key.Address(), key, force); err != nil {
		return err
	}
	a.note("The key is only in the key store of this computer. For a backup: tealgokit task wallet backup %s", alias)
	result := map[string]string{"address": key.Address().String(), "alias": alias}
	switch form {
	case "alias":
		fmt.Fprintf(a.out, "%s has the alias %s\n", key.Address(), alias)
		return nil
	case "file":
		text, err := json.MarshalIndent(result, "", "  ")
		if err == nil {
			err = replace(file, append(text, '\n'))
		}
		if err == nil {
			fmt.Fprintf(a.out, "Output written to %s\n", file)
		}
		return err
	}
	return a.json(result)
}

func tryStore(ring *keys.Ring, name string) error {
	_, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		return err
	}
	key, err := keys.FromPrivate(private)
	if err != nil {
		return err
	}
	if err := ring.Add(name, key.Address(), key); err != nil {
		return err
	}
	return ring.Remove(name)
}

// progress says what to expect once it knows how fast this machine is, and on a
// terminal goes on with it.
func (a *app) progress(ctx context.Context, search *vanity.Search, cores int, tried *atomic.Uint64, start time.Time) {
	live := isatty.IsTerminal(os.Stderr.Fd())
	a.note("One of %s addresses matches. The search uses %d cores", count(1/search.Chance()), cores)
	for wait := time.Second; ; wait = 5 * time.Second {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		rate := float64(tried.Load()) / time.Since(start).Seconds()
		if rate == 0 {
			continue
		}
		a.note("%s addresses in %s, %s a second. From now on half of all searches end within %s, 95 of 100 within %s",
			count(float64(tried.Load())), about(time.Since(start)), count(rate), about(search.Time(rate, 0.5)), about(search.Time(rate, 0.95)))
		if !live {
			<-ctx.Done()
			return
		}
	}
}

// count writes a large number for people.
func count(n float64) string {
	for _, unit := range []struct {
		size float64
		name string
	}{{1e18, ""}, {1e12, " trillion"}, {1e9, " billion"}, {1e6, " million"}} {
		if n >= unit.size {
			if unit.name == "" {
				return fmt.Sprintf("%.1e", n)
			}
			return fmt.Sprintf("%.1f%s", n/unit.size, unit.name)
		}
	}
	return fmt.Sprintf("%.0f", math.Ceil(n))
}

// about writes a time in the unit that fits.
func about(d time.Duration) string {
	const day = 24 * time.Hour
	for _, unit := range []struct {
		size time.Duration
		name string
	}{{365 * day, "years"}, {day, "days"}, {time.Hour, "hours"}, {time.Minute, "minutes"}} {
		if d == math.MaxInt64 {
			return "more than 290 years"
		}
		if d >= 2*unit.size {
			return fmt.Sprintf("%.0f %s", float64(d)/float64(unit.size), unit.name)
		}
	}
	return fmt.Sprintf("%.1f seconds", d.Seconds())
}
