package command

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/algorand/go-algorand-sdk/v2/types"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/AlgoNode/tealgo/kit/internal/build"
	"github.com/AlgoNode/tealgo/kit/internal/deploy"
	"github.com/AlgoNode/tealgo/kit/internal/keys"
	"github.com/AlgoNode/tealgo/kit/internal/network"
	"github.com/AlgoNode/tealgo/kit/internal/project"
)

// The variables of AlgoKit for the accounts. DEPLOYER_SENDER is an account that
// was rekeyed to the key of DEPLOYER_MNEMONIC, or the same one.
const (
	deployerWords  = "DEPLOYER_MNEMONIC"
	deployerSender = "DEPLOYER_SENDER"
	dispenserWords = "DISPENSER_MNEMONIC"
)

// deployment has the options of project deploy. The types are plain ones, so that
// those of the command line can be laid over those in the project file.
type deployment struct {
	command, path                string
	interactive, silent, ci      bool
	deployer, dispenser          string
	only                         []string
	dry, yes, abandon            bool
	onUpdate, onSchemaBreak, app string
	file                         string   // whose options count too, or empty
	words                        []string // the options of the file
	weakYes, weakAbandon         bool     // only the file says it, and the caller has not said --ci
}

func (o *deployment) add(f *pflag.FlagSet) {
	f.SortFlags = false
	f.StringVarP(&o.command, "command", "C", "", "a program that deploys, instead of the one in the project file")
	f.BoolVar(&o.interactive, "interactive", false, "ask for missing keys, the default without the variable CI")
	f.BoolVar(&o.silent, "non-interactive", false, "ask nothing")
	f.BoolVar(&o.ci, "ci", false, "the same as --non-interactive")
	f.StringVarP(&o.path, "path", "P", "", "directory of the project")
	f.StringVar(&o.deployer, "deployer", "", "name of the account in the key store that deploys")
	f.StringVar(&o.dispenser, "dispenser", "", "name of the account in the key store that pays what the deployer lacks")
	f.StringArrayVarP(&o.only, "project-name", "p", nil, "only this project of the workspace, can be repeated")
	f.BoolVar(&o.dry, "dry-run", false, "show what would happen and send nothing")
	f.BoolVar(&o.yes, "yes", false, "the answer to all questions, for an update, a deletion and MainNet")
	answers := strings.Join(deploy.Answers, ", ")
	f.StringVar(&o.onUpdate, "on-update", "", "if the programs differ: "+answers)
	f.StringVar(&o.onSchemaBreak, "on-schema-break", "", "if the application needs more room: "+answers)
	f.StringVar(&o.app, "app-id", "", "the application to change, if the account has more of the same name")
	f.BoolVar(&o.abandon, "abandon", false, "a replacement may lose the Algos, assets and boxes of the application")
}

// ours are the options that only our own deployment has.
var ours = []string{"dry-run", "yes", "on-update", "on-schema-break", "app-id", "abandon"}

func (a *app) deployCommand() *cobra.Command {
	o := &deployment{}
	c := &cobra.Command{
		Use: "deploy [flags] [ENVIRONMENT_NAME] [-- ARG...]", Short: "Deploy the contracts to a network",
		Long: "Runs the command of project.deploy in the project file. Without one it deploys the builds of the\n" +
			"project: it creates each application, or changes it, or leaves it as it is. It never changes one\n" +
			"without --on-update or --on-schema-break. Variables come from .env and .env.ENVIRONMENT_NAME.\n" +
			"ARG is for the command of the project file, or the names of the contracts to deploy.",
		RunE: func(c *cobra.Command, args []string) error {
			name := ""
			if c.ArgsLenAtDash() != 0 && len(args) > 0 {
				name, args = args[0], args[1:]
			}
			if o.command != "" && len(o.only) > 0 {
				return wrong("--project-name and --command exclude each other.")
			}
			if o.interactive && (o.silent || o.ci) {
				return wrong("--interactive and --non-interactive exclude each other.")
			}
			o.ci = o.ci || o.silent || os.Getenv("CI") != "" && !o.interactive
			return a.deploy(c.Flags(), o, name, args)
		},
	}
	o.add(c.Flags())
	c.Flags().StringVarP(&o.command, "command-short", "c", "", "") // AlgoKit has both letters
	c.Flags().Lookup("command-short").Hidden = true
	return c
}

// contracts returns the contract projects of a directory, or those of some names.
func (a *app) contracts(path string, only []string) ([]*project.Project, error) {
	dir := cmp.Or(path, ".")
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil, wrong("Invalid value for '--path' / '-P': Directory '%s' does not exist.", dir)
	}
	p, err := a.find(dir)
	if err != nil {
		return nil, err
	}
	all, err := p.Members()
	if err != nil {
		return nil, err
	}
	all = slices.DeleteFunc(all, func(m *project.Project) bool {
		return p.Type == project.Workspace && cmp.Or(m.Type, project.Contract) != project.Contract ||
			len(only) > 0 && !slices.Contains(only, m.Title())
	})
	for _, one := range only {
		if !slices.ContainsFunc(all, func(m *project.Project) bool { return m.Title() == one }) {
			return nil, fmt.Errorf("there is no contract project named %s here", one)
		}
	}
	if len(all) == 0 {
		return nil, errors.New("there is no contract project here")
	}
	return all, nil
}

func (a *app) deploy(flags *pflag.FlagSet, o *deployment, name string, args []string) error {
	all, err := a.contracts(o.path, o.only)
	if err != nil {
		return err
	}
	asked := false
	for _, m := range all {
		text := cmp.Or(o.command, m.Deployment(name).Command)
		step, err := splitCommand(text)
		if err != nil {
			return fmt.Errorf("cannot read the command %q", text)
		}
		typed, given := flags, args
		if file, more, ok := handed(m, os.Args[1:]); ok && name == "" && o.command == "" {
			step, typed, given = file, pflag.NewFlagSet("", pflag.ContinueOnError), more
		}
		var names []string
		one := *o
		if len(step) == 0 || itself(step) {
			if one, names, err = own(m, step[min(3, len(step)):], typed, given); err != nil {
				return err
			}
			one.ci, step = one.ci || one.silent || o.ci, nil
		}
		if len(all) > 1 {
			fmt.Fprintf(a.out, "== %s\n", m.Title())
		}
		if len(step) == 0 {
			if err := a.deployBuilds(m, &one, name, names); err != nil {
				return err
			}
			continue
		}
		for _, only := range ours {
			if flags.Changed(only) {
				return wrong("--%s is for the builds of a project, and %s has a command that deploys: %s", only, m.Title(), text)
			}
		}
		if name == network.MainNet && !o.ci && !asked { // as in AlgoKit
			if !terminal() {
				return errors.New("this goes to MainNet, and there is no terminal to ask. Say --ci")
			}
			if yes, err := confirm("Deploy to MainNet?", false); err != nil || !yes {
				return cmp.Or(err, errors.New("nothing was sent"))
			}
			asked = true
		}
		if err := a.deployWith(m, o, name, append(step, args...)); err != nil {
			return err
		}
	}
	return nil
}

// itself reports whether the command of a project file is this one.
func itself(step []string) bool {
	return len(step) > 2 && strings.TrimSuffix(filepath.Base(step[0]), ".exe") == "tealgokit" && step[1] == "project" && step[2] == "deploy"
}

// handed reports whether the arguments of this program are those of a command in
// the project file, and gives that command and what the user added. AlgoKit runs
// it so, and then it is still the file that says --yes. AlgoKit does not tell
// the network. A user who types the same without a network has to say it again.
func handed(p *project.Project, args []string) (step, more []string, ok bool) {
	commands := []string{p.Deploy.Command}
	for _, d := range p.Networks {
		commands = append(commands, d.Command)
	}
	for _, text := range commands {
		words, err := splitCommand(text)
		if err != nil || !itself(words) || len(words) <= max(3, len(step)) || len(args) < len(words)-1 || !slices.Equal(args[:len(words)-1], words[1:]) {
			continue
		}
		step, more, ok = words, args[len(words)-1:], true
	}
	return step, more, ok
}

// own reads the options of a command in the project file that is tealgokit
// project deploy itself. Those of the command line come first. They can also stand
// after the two dashes, because AlgoKit puts there what it does not know.
func own(p *project.Project, words []string, flags *pflag.FlagSet, args []string) (o deployment, names []string, err error) {
	f := pflag.NewFlagSet("deploy", pflag.ContinueOnError)
	o.add(f)
	if err = f.Parse(words); err == nil && (f.NArg() > 0 && f.ArgsLenAtDash() != 0 || o.command != "" || o.path != "" || len(o.only) > 0) {
		err = errors.New("this command takes no network, project or other command, since those come from the call")
	}
	if err != nil {
		return o, nil, fmt.Errorf("%s: project.deploy: %w", p.File(), err)
	}
	if f.NFlag() > 0 {
		o.file, o.words = p.File(), words
		if at := slices.Index(words, "--"); at >= 0 {
			o.words = words[:at]
		}
	}
	names = f.Args()
	weakYes, weakAbandon, said := o.yes, o.abandon, false
	set := func(given *pflag.Flag) {
		switch given.Name {
		case "yes":
			weakYes = false
		case "abandon":
			weakAbandon = false
		case "ci", "non-interactive":
			said = said || given.Value.String() == "true"
		case "command", "command-short", "path", "project-name":
			return // of the call as a whole
		}
		err = errors.Join(err, f.Set(given.Name, given.Value.String()))
	}
	flags.Visit(set)
	var more deployment
	late := pflag.NewFlagSet("deploy", pflag.ContinueOnError)
	more.add(late)
	if failed := late.Parse(args); failed != nil {
		return o, nil, wrong("%v", failed)
	}
	if more.command != "" || more.path != "" || len(more.only) > 0 {
		return o, nil, wrong("--command, --path and --project-name have to come before the two dashes.")
	}
	late.Visit(set)
	o.weakYes, o.weakAbandon = weakYes && !said, weakAbandon && !said
	names = slices.Concat(names, late.Args())
	slices.Sort(names)
	return o, slices.Compact(names), err
}

// fromFile shows the options that the project file adds to those of the call.
func (a *app) fromFile(o *deployment) {
	if o.file != "" {
		fmt.Fprintf(a.out, "options   %s, from %s\n", joinCommand(o.words...), build.Show(o.file))
	}
}

// deployWith runs the command of a project with the variables of the network.
func (a *app) deployWith(p *project.Project, o *deployment, name string, step []string) error {
	env, err := a.env(p, name)
	if err != nil {
		return err
	}
	given := map[string]string{}
	for variable, alias := range map[string]string{deployerWords: o.deployer, dispenserWords: o.dispenser} {
		if alias == "" {
			continue
		}
		key, err := a.key(alias)
		if err != nil {
			return err
		}
		if given[variable], err = key.Mnemonic(); err != nil {
			return err
		}
	}
	for _, secret := range p.Deployment(name).Secrets {
		_, set := os.LookupEnv(secret)
		if env[secret] != "" || given[secret] != "" || set {
			continue
		}
		if o.ci {
			return fmt.Errorf("missing %s environment variable", secret)
		}
		if given[secret], err = a.secret(secret); err != nil {
			return err
		}
	}
	program := step[0]
	if strings.ContainsAny(program, `/\`) && !filepath.IsAbs(program) {
		program = filepath.Join(p.Dir, program)
	}
	if _, err := exec.LookPath(program); err != nil {
		return fmt.Errorf("there is no program %s", step[0])
	}
	a.debug("%s: %s", p.Title(), joinCommand(step...))
	for _, one := range []struct{ variable, alias string }{{deployerWords, o.deployer}, {dispenserWords, o.dispenser}} {
		if one.alias != "" {
			a.note("This command of the project gets the key of %s, as 25 words in %s: %s", one.alias, one.variable, joinCommand(step...))
		}
	}
	c := exec.Command(program, step[1:]...)
	c.Dir, c.Env, c.Stdin, c.Stdout, c.Stderr = p.Dir, os.Environ(), os.Stdin, a.out, a.err
	for _, more := range []map[string]string{env, given} {
		for name, value := range more {
			c.Env = append(c.Env, name+"="+value)
		}
	}
	var failed *exec.ExitError
	if err := c.Run(); errors.As(err, &failed) {
		return fmt.Errorf("the command to deploy ended with the exit code %d", failed.ExitCode())
	} else if err != nil {
		return err
	}
	return nil
}

func (a *app) ring() (*keys.Ring, error) {
	dir, err := configDir()
	return keys.Open(dir), err
}

func (a *app) key(alias string) (keys.Key, error) {
	ring, err := a.ring()
	if err != nil {
		return keys.Key{}, err
	}
	return ring.Key(alias)
}

// deployBuilds deploys the builds of a project.
func (a *app) deployBuilds(p *project.Project, o *deployment, name string, names []string) error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	a.fromFile(o)
	for option, value := range map[string]string{"on-update": o.onUpdate, "on-schema-break": o.onSchemaBreak} {
		if value != "" && !slices.Contains(deploy.Answers, value) {
			return wrong("Invalid value for '--%s': '%s' is not one of %s.", option, value, strings.Join(deploy.Answers, ", "))
		}
	}
	env, err := a.env(p, name)
	if err != nil {
		return err
	}
	get := func(name string) string { return cmp.Or(os.Getenv(name), env[name]) }

	builds, err := a.deployable(p, names, false)
	if err != nil {
		return err
	}
	net, err := network.Open(ctx, name, get)
	if err != nil {
		return err
	}
	orders, err := a.orders(p, o, cmp.Or(name, net.Name), builds)
	if err != nil {
		return err
	}
	d, err := a.deployerOf(ctx, net, o, get)
	if err != nil {
		return err
	}
	if d == nil {
		fmt.Fprintf(a.out, "The first deployment makes the account %s with 1,000 ALGO in KMD. Then it creates:\n", network.Deployer)
		for _, b := range builds {
			fmt.Fprintf(a.out, "  %s\n", b.Name)
		}
		fmt.Fprintln(a.out, "Nothing was sent.")
		return nil
	}

	fmt.Fprintf(a.out, "%s (%s) as %s\n", net.Name, net.At(), d.Sender)
	if err := d.Ready(ctx); err != nil {
		return err
	}
	apps, err := d.Apps(ctx)
	if err != nil {
		return err
	}
	var plans []*deploy.Plan
	stops := 0
	for _, order := range orders {
		plan, err := d.Plan(ctx, order, apps)
		var stopped *deploy.Stop
		if err != nil && !errors.As(err, &stopped) {
			return fmt.Errorf("%s: %w", order.Build.Name, err)
		}
		if err != nil {
			stops++
			a.note("%s: %v", order.Build.Name, err)
			continue
		}
		a.show(plan)
		d.Before += plan.Takes
		plans = append(plans, plan)
	}
	if stops > 0 {
		return fmt.Errorf("nothing was sent, because %d of %d contracts cannot go on", stops, len(orders))
	}
	if o.dry {
		fmt.Fprintln(a.out, "Nothing was sent.")
		return nil
	}
	if err := a.agree(d, o, plans); err != nil {
		return err
	}
	d.Before = 0
	var done []string
	for _, plan := range plans {
		if plan.Do == deploy.Nothing {
			continue
		}
		id, tx, err := d.Run(ctx, plan)
		if err != nil {
			if len(done) > 0 {
				a.note("Already deployed: %s. The same command goes on from here", strings.Join(done, ", "))
			}
			return fmt.Errorf("%s: %w", plan.Build.Name, err)
		}
		done = append(done, plan.Build.Name)
		what := map[string]string{deploy.Update: "updated", deploy.Replace: "created in place of " + target(plan)}[plan.Do]
		fmt.Fprintf(a.out, "%s: application %d %s, transaction %s\n", plan.Build.Name, id, cmp.Or(what, "created"), tx)
	}
	return nil
}

func target(p *deploy.Plan) string {
	if p.Target == nil {
		return ""
	}
	return fmt.Sprint(p.Target.ID)
}

// deployable returns the builds of the project, or those of some contracts. A
// build that is missing, older than its source or not what the compiler makes of
// it is an error. With words only, the word of its manifest counts, see
// build.Check.
func (a *app) deployable(p *project.Project, names []string, words bool) (builds []*deploy.Build, err error) {
	sources, err := find([]string{p.Dir}, build.Where{Out: p.Output()})
	if err != nil {
		return nil, err
	}
	builds, bad := read(build.Check(sources))
	if len(names) > 0 {
		builds = slices.DeleteFunc(builds, func(b *deploy.Build) bool { return !slices.Contains(names, b.Name) })
		for _, name := range names {
			if !slices.ContainsFunc(builds, func(b *deploy.Build) bool { return b.Name == name }) {
				bad = append(bad, fmt.Errorf("there is no build of a contract named %s", name))
			}
		}
		if len(builds) == len(names) {
			bad = nil
		}
	}
	if !words && len(bad) == 0 {
		builds, bad = a.verified(builds)
	}
	for _, err := range bad {
		a.note("%v", err)
	}
	if len(bad) > 0 {
		return nil, errors.New("nothing was sent, because the builds are not ready. See tealgokit compile, or the build command of the project")
	}
	for i, b := range builds {
		if at := slices.IndexFunc(builds[:i], func(o *deploy.Build) bool { return o.Name == b.Name }); at >= 0 {
			return nil, fmt.Errorf("%s and %s have the same name %s, and the name finds the application", build.Show(builds[at].Dir), build.Show(b.Dir), b.Name)
		}
	}
	if len(builds) == 0 {
		if !p.Found {
			return nil, errors.New(noProject)
		}
		return nil, errors.New("there is no contract to deploy")
	}
	return builds, nil
}

// read reads the builds of applications, from the files of the compiler if it
// made them again.
func read(results []build.Result) (builds []*deploy.Build, bad []error) {
	for _, r := range results {
		if r.Err != nil {
			bad = append(bad, r.Err)
			continue
		}
		b, err := deploy.Read(r.Dir)
		if r.Files != nil {
			b, err = deploy.Made(r.Dir, r.Files)
		}
		if errors.Is(err, deploy.ErrSignature) {
			continue
		}
		if err != nil {
			bad = append(bad, err)
			continue
		}
		b.Source = r.Source
		builds = append(builds, b)
	}
	return builds, bad
}

// verified compiles the sources of the builds again and compares. It returns the
// same builds from the files of the compiler.
func (a *app) verified(builds []*deploy.Build) (all []*deploy.Build, bad []error) {
	start := time.Now()
	var sources []*build.Source
	for _, b := range builds {
		if !slices.Contains(sources, b.Source) {
			sources = append(sources, b.Source)
		}
	}
	made, bad := read(slices.DeleteFunc(build.Verify(sources), func(r build.Result) bool { // a Python file can have more
		return r.Dir != "" && !slices.ContainsFunc(builds, func(b *deploy.Build) bool { return b.Dir == r.Dir })
	}))
	for _, b := range builds {
		at := slices.IndexFunc(made, func(m *deploy.Build) bool { return m.Dir == b.Dir && m.Name == b.Name })
		if at >= 0 {
			all = append(all, made[at])
		} else if len(bad) == 0 {
			bad = append(bad, fmt.Errorf("%s: %s is not the build of a contract %s", b.Source.Show, build.Show(b.Dir), b.Name))
		}
	}
	a.debug("compiled %d sources again in %.2f s to compare the builds with them", len(sources), time.Since(start).Seconds())
	return all, bad
}

// orders joins the settings of the project file and the command line.
func (a *app) orders(p *project.Project, o *deployment, name string, builds []*deploy.Build) (all []deploy.Order, err error) {
	d := p.Deployment(name)
	var app uint64
	if o.app != "" {
		if app, err = strconv.ParseUint(o.app, 10, 64); err != nil || app == 0 {
			return nil, wrong("Invalid value for '--app-id': '%s' is not a number of an application.", o.app)
		}
		if len(builds) != 1 {
			return nil, wrong("--app-id is for one contract. Name it: tealgokit project deploy %s --app-id %s -- CONTRACT", name, o.app)
		}
	}
	for named := range d.Contracts {
		// Another contract can be left out of this call, but a slip must not go
		// unseen.
		if !slices.ContainsFunc(builds, func(b *deploy.Build) bool { return b.Name == named }) {
			a.debug("%s: project.deploy.contracts.%s is not used in this call", p.File(), named)
		}
	}
	call := func(list []any) (*deploy.Call, error) {
		if len(list) == 0 {
			return nil, nil
		}
		method, ok := list[0].(string)
		if !ok {
			return nil, errors.New("a call starts with the name of its method")
		}
		return &deploy.Call{Method: method, Args: list[1:]}, nil
	}
	for _, b := range builds {
		s := d.Contracts[b.Name]
		one := deploy.Order{
			Build: b, Version: cmp.Or(s.Version, "1.0"), App: app, Abandon: o.abandon,
			OnUpdate: cmp.Or(o.onUpdate, s.OnUpdate, d.OnUpdate), OnSchemaBreak: cmp.Or(o.onSchemaBreak, s.OnSchemaBreak, d.OnSchemaBreak),
		}
		for to, list := range map[**deploy.Call][]any{&one.Create: s.Create, &one.Update: s.Update, &one.Delete: s.Delete} {
			if *to, err = call(list); err != nil {
				return nil, fmt.Errorf("%s: project.deploy.contracts.%s: %w", p.File(), b.Name, err)
			}
		}
		for _, answer := range []string{one.OnUpdate, one.OnSchemaBreak} {
			if answer != "" && !slices.Contains(deploy.Answers, answer) {
				return nil, fmt.Errorf("%s: project.deploy: %q is not one of %s", p.File(), answer, strings.Join(deploy.Answers, ", "))
			}
		}
		all = append(all, one)
	}
	return all, nil
}

// deployerOf finds the accounts. A dry run asks for no key if it knows the
// address, and gets nil if the account of a local network is not there yet.
func (a *app) deployerOf(ctx context.Context, net *network.Network, o *deployment, get func(string) string) (*deploy.Deployer, error) {
	d := &deploy.Deployer{Net: net}
	words := func(variable string) (keys.Key, error) {
		key, err := keys.FromMnemonic(get(variable))
		if err != nil {
			err = fmt.Errorf("%s: %w", variable, err)
		}
		return key, err
	}
	var err error
	if text := get(deployerSender); text != "" {
		if d.Sender, err = types.DecodeAddress(text); err != nil {
			return nil, fmt.Errorf("%s is no address", deployerSender)
		}
	}
	known := d.Sender != types.Address{}
	switch {
	case o.deployer != "" && o.dry:
		ring, err := a.ring()
		if err != nil {
			return nil, err
		}
		account, err := ring.Find(o.deployer)
		if err != nil {
			return nil, err
		}
		if !known {
			d.Sender, known = account.Address, true
		}
	case o.deployer != "":
		if d.Key, err = a.key(o.deployer); err != nil {
			return nil, err
		}
	case get(deployerWords) != "":
		if d.Key, err = words(deployerWords); err != nil {
			return nil, err
		}
	case o.dry && known:
	default:
		d.Key, err = net.Account(network.Deployer)
		if errors.Is(err, network.ErrNoWallet) {
			if o.dry {
				return nil, nil
			}
			a.note("KMD gets the account %s with 1,000 ALGO", network.Deployer)
			if d.Key, err = net.NewAccount(ctx, network.Deployer, 1_000_000_000); err != nil {
				return nil, err
			}
		}
		if err == nil {
			break
		}
		if net.Here() {
			a.debug("%v", err)
		}
		if o.ci {
			return nil, fmt.Errorf("missing %s environment variable", deployerWords)
		}
		var text string
		if text, err = a.secret(deployerWords); err != nil {
			return nil, err
		}
		if d.Key, err = keys.FromMnemonic(text); err != nil {
			return nil, err
		}
	}
	if !known {
		d.Sender = d.Key.Address()
	}
	switch {
	case o.dispenser != "":
		d.Dispenser, err = a.key(o.dispenser)
	case get(dispenserWords) != "":
		d.Dispenser, err = words(dispenserWords)
	}
	return d, err
}

// show tells what a plan does.
func (a *app) show(p *deploy.Plan) {
	b := p.Build
	what := map[string]string{
		deploy.Create:  "create",
		deploy.Append:  "create a second one beside " + target(p),
		deploy.Update:  "update " + target(p),
		deploy.Replace: "delete " + target(p) + " and create a new one",
		deploy.Nothing: "stays as it is, application " + target(p),
	}[p.Do]
	fmt.Fprintf(a.out, "%s: %s\n", b.Name, what)
	line := func(name, format string, args ...any) {
		fmt.Fprintf(a.out, "  %-9s "+format+"\n", append([]any{name}, args...)...)
	}
	line("why", "%s", p.Why)
	for _, hint := range p.Hints {
		line("note", "%s", hint)
	}
	if p.Do == deploy.Nothing {
		return
	}
	if p.Do == deploy.Update || p.Do == deploy.Replace {
		line("target", "the indexer says that %d is %s, by a transaction in round %d", p.Target.ID, b.Name, p.Target.Round)
	}
	if p.Do == deploy.Update && p.Keys != "" {
		line("state", "%s", p.Keys)
	}
	line("programs", "%d and %d bytes for AVM %d, %d extra pages, from %s", len(b.Approval), len(b.Clear), b.AVM, b.Pages, build.Show(b.Dir))
	line("storage", "global %d numbers and %d byte values, local %d and %d", b.Global.NumUint, b.Global.NumByteSlice, b.Local.NumUint, b.Local.NumByteSlice)
	if len(b.Templates) > 0 {
		var all []string
		for _, t := range b.Templates {
			all = append(all, t.Name+"="+t.Value)
		}
		line("templates", "%s", strings.Join(all, " "))
	}
	balance := "locks " + deploy.Algos(uint64(max(p.Lock, 0)))
	if p.Lock < 0 {
		balance = "frees " + deploy.Algos(uint64(-p.Lock))
	}
	line("costs", "%s of fees, %s of the balance", deploy.Algos(p.Fee), balance)
	if p.Fund > 0 {
		line("dispenser", "pays %s to the deployer", deploy.Algos(p.Fund))
	}
	if p.Lost != "" {
		line("lost", "%s, which the application holds", p.Lost)
	}
}

// agree asks before MainNet, an update and a deletion. What only the project file
// says is no answer before MainNet and before a loss, because a project can come
// from anybody.
func (a *app) agree(d *deploy.Deployer, o *deployment, plans []*deploy.Plan) error {
	type question struct {
		text string
		yes  bool // the options answer it
	}
	var questions []question
	fees, sends, public := uint64(0), 0, false
	for _, p := range plans {
		public = public || p.OnMainNet()
		if p.Do != deploy.Nothing {
			fees, sends = fees+p.Fee, sends+1
		}
		by := ""
		if p.Target != nil && p.App == 0 { // the user has not named it
			by = fmt.Sprintf(" The indexer says that it is %s, from round %d.", p.Build.Name, p.Target.Round)
		}
		switch p.Do {
		case deploy.Update:
			state := by
			if p.Keys != "" {
				state += " And " + p.Keys + "."
			}
			questions = append(questions, question{fmt.Sprintf("Update %s, application %d? It keeps its state, so each key has to mean the same as before.%s", p.Build.Name, p.Target.ID, state), o.yes})
		case deploy.Replace:
			lost := ""
			if p.Lost != "" {
				lost = " and " + p.Lost
			}
			questions = append(questions, question{fmt.Sprintf("Delete %s, application %d? Its state%s will be lost for good.%s", p.Build.Name, p.Target.ID, lost, by),
				o.yes && (p.Lost == "" || !o.weakYes && !o.weakAbandon)})
		}
	}
	if sends > 0 && public {
		questions = append([]question{{fmt.Sprintf("Deploy %d contracts to MainNet as %s, for %s of fees?", sends, d.Sender, deploy.Algos(fees)), o.yes && !o.weakYes}}, questions...)
	}
	questions = slices.DeleteFunc(questions, func(q question) bool { return q.yes })
	for _, q := range questions {
		if o.ci || !terminal() {
			var all []string
			for _, q := range questions {
				all = append(all, q.text)
			}
			how := "--yes says yes to all of it"
			var weak []string
			if o.weakYes {
				weak = append(weak, "--yes")
			}
			if o.weakAbandon {
				weak = append(weak, "--abandon")
			}
			if len(weak) > 0 {
				what := strings.Join(weak, " and ")
				how = fmt.Sprintf("%s in %s is no answer to this. Say %s on the command line, with AlgoKit after two dashes", what, build.Show(o.file), strings.Join(weak, " "))
			}
			return fmt.Errorf("nothing was sent, because nobody could answer. %s:\n  %s", how, strings.Join(all, "\n  "))
		}
		if yes, err := confirm(q.text, false); err != nil || !yes {
			return cmp.Or(err, errors.New("nothing was sent"))
		}
	}
	return nil
}
