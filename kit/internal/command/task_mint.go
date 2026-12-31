package command

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/algorand/go-algorand-sdk/v2/client/v2/common/models"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"

	"github.com/AlgoNode/tealgo/kit/internal/ipfs"
	"github.com/AlgoNode/tealgo/kit/internal/network"
)

// asset values of task mint.
type mint struct {
	creator, name, unit, image, metadata, network string
	total                                         uint64
	decimals                                      uint32
	nft, ft, mutable, immutable                   bool
	o                                             consent
}

func (a *app) mintCommand() *cobra.Command {
	var m mint
	c := &cobra.Command{
		Use: "mint [flags]", Short: "Make an asset with an image and metadata on IPFS",
		Long: "Uploads the image and the metadata to IPFS with your account at Pinata, where everybody can get\n" +
			"them, and makes the asset. A mutable asset follows ARC-19: its creator can change the metadata\n" +
			"later. An immutable one follows ARC-3. At a terminal it asks for what is missing.",
		Args: noArgs,
		RunE: func(c *cobra.Command, _ []string) error { return a.mint(c, m) },
	}
	f := c.Flags()
	f.StringVar(&m.creator, "creator", "", "`ADDRESS` or alias of the creator [required]")
	f.StringVar(&m.name, "name", "", "`NAME` of the asset, up to 32 bytes [required]")
	f.StringVarP(&m.unit, "unit", "u", "", "`NAME` of the unit, up to 8 bytes [required]")
	f.Uint64VarP(&m.total, "total", "t", 1, "`NUMBER` of units in the smallest unit")
	f.Uint32VarP(&m.decimals, "decimals", "d", 0, "`NUMBER` of decimals")
	f.BoolVar(&m.nft, "nft", true, "check that the supply is that of an NFT: 1, or 10 with 1 decimal, 100 with 2 and so on")
	f.BoolVar(&m.ft, "ft", false, "do not check that")
	f.StringVarP(&m.image, "image", "i", "", "`FILE` with the image [required]")
	f.StringVarP(&m.metadata, "metadata", "m", "", "`FILE` with metadata of ARC-3, to which the image is added")
	f.BoolVar(&m.mutable, "mutable", true, "ARC-19: the creator can change the metadata later")
	f.BoolVar(&m.immutable, "immutable", false, "ARC-3: nobody can change anything")
	networkFlag(c, &m.network)
	m.o.ask(c)
	return c
}

func short(what string, limit int) func(string) error {
	return func(text string) error {
		if len(text) > limit {
			return fmt.Errorf("%s must be %d bytes or less", what, limit)
		}
		return nil
	}
}

func number(limit uint64) func(string) error {
	return func(text string) error {
		if n, err := strconv.ParseUint(text, 10, 64); err != nil || n > limit {
			return fmt.Errorf("a number from 0 to %d", limit)
		}
		return nil
	}
}

func isImage(name string) error {
	_, err := imageType(name)
	return err
}

// complete asks for all values that are missing if one is missing that has to be
// there.
func (m *mint) complete(c *cobra.Command) error {
	given := c.Flags().Changed
	for one, other := range map[string]string{"nft": "ft", "mutable": "immutable"} {
		if given(one) && given(other) {
			return wrong("--%s and --%s exclude each other", one, other)
		}
	}
	ask := m.creator == "" || m.name == "" || m.unit == "" || m.image == ""
	none := func(string) error { return nil }
	for _, one := range []struct {
		option, title string
		value         *string
		check         func(string) error
	}{
		{"--creator", "Address or alias of the creator", &m.creator, none},
		{"--name", "Name of the asset", &m.name, short("the name", types.AssetNameMaxLen)},
		{"--unit' / '-u", "Name of the unit", &m.unit, short("the name of the unit", types.AssetUnitNameMaxLen)},
		{"--image' / '-i", "File with the image", &m.image, isImage},
	} {
		if err := missing(one.option, one.title, one.value, one.check); err != nil {
			return err
		}
		if err := one.check(*one.value); err != nil {
			return wrong("Invalid value for '%s': %v.", one.option, err)
		}
	}
	if m.decimals > types.AssetMaxNumberOfDecimals {
		return wrong("Invalid value for '--decimals' / '-d': the limit is %d.", types.AssetMaxNumberOfDecimals)
	}
	m.nft, m.mutable = m.nft && !m.ft, m.mutable && !m.immutable
	if !ask {
		return nil
	}
	total, decimals := fmt.Sprint(m.total), fmt.Sprint(m.decimals)
	var fields []huh.Field
	add := func(field huh.Field, options ...string) {
		for _, option := range options {
			if given(option) {
				return
			}
		}
		fields = append(fields, field)
	}
	add(huh.NewInput().Title("Supply in the smallest unit").Value(&total).Validate(number(1<<64-1)), "total")
	add(huh.NewInput().Title("Decimals").Value(&decimals).Validate(number(types.AssetMaxNumberOfDecimals)), "decimals")
	add(huh.NewConfirm().Title("Check that the supply is that of an NFT?").Value(&m.nft), "nft", "ft")
	add(huh.NewConfirm().Title("Shall the metadata be mutable (ARC-19)?").Value(&m.mutable), "mutable", "immutable")
	add(huh.NewSelect[string]().Title("Network").Options(huh.NewOptions(networks...)...).Value(&m.network), "network")
	if len(fields) == 0 {
		return nil
	}
	if err := questions(os.Stderr, huh.NewForm(huh.NewGroup(fields...))); err != nil {
		return err
	}
	var err error
	if m.total, err = strconv.ParseUint(total, 10, 64); err != nil {
		return err
	}
	n, err := strconv.ParseUint(decimals, 10, 32)
	m.decimals = uint32(n)
	return err
}

// imageType returns the media type of an image by the name of the file, or else
// by its first bytes.
func imageType(name string) (string, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	head := make([]byte, 512)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", fmt.Errorf("%s cannot be read or is empty", name)
	}
	kind, _, _ := mime.ParseMediaType(cmp.Or(mime.TypeByExtension(strings.ToLower(filepath.Ext(name))), http.DetectContentType(head[:n])))
	if !strings.HasPrefix(kind, "image/") {
		return "", fmt.Errorf("%s is no image", name)
	}
	return kind, nil
}

func (a *app) mint(c *cobra.Command, m mint) error {
	if err := m.complete(c); err != nil {
		return err
	}
	if m.total == 0 {
		return wrong("Invalid value for '--total' / '-t': an asset needs at least one unit.")
	}
	if m.nft && !ipfs.Whole(m.total, m.decimals) {
		return errors.New("the supply is not that of an NFT: it has to be 1 without decimals, or 10 with 1 decimal, 100 with 2 and so on. For another supply say --ft")
	}
	image, err := ipfs.Local(m.image)
	if err != nil {
		return err
	}
	kind, err := imageType(m.image)
	if err != nil {
		return err
	}
	var given []byte
	if m.metadata != "" {
		if given, err = os.ReadFile(m.metadata); err != nil {
			return wrong("Invalid value for '--metadata' / '-m': %v", err)
		}
	}
	// This finds a mistake in the file before anything is public.
	if _, err := ipfs.Describe(given, m.name, m.decimals, ipfs.Stored{}, kind); err != nil {
		return err
	}
	token, err := pinataToken()
	if err != nil {
		return err
	}
	ctx, stop := interruptible()
	defer stop()
	d, err := a.desk()
	if err != nil {
		return err
	}
	if err := d.online(ctx, m.network); err != nil {
		return err
	}
	creator, key, err := d.signer(ctx, m.creator)
	if err != nil {
		return err
	}
	info, err := d.net.Algod.AccountInformation(creator.String()).Exclude([]string{"all"}).Do(ctx)
	if err != nil {
		return failure(err)
	}
	if err := affords(info); err != nil {
		return fmt.Errorf("%s: %w", d.account(creator), err)
	}
	if network.Named(d.net.Genesis) == network.MainNet { // before the files are public
		if err := d.consents(m.o.yes, "--yes", fmt.Sprintf("Upload %s and its metadata to IPFS, where everybody can get them for good, for an asset on MainNet?", filepath.Base(m.image))); err != nil {
			return err
		}
	}
	a.note("The image goes to Pinata")
	stored, err := ipfs.Upload(ctx, token, image)
	if err != nil {
		return err
	}
	a.note("Image: ipfs://%s", stored.CID)
	if !stored.Checked {
		a.note(ipfs.Unchecked, stored.CID)
	}
	meta, err := ipfs.Describe(given, m.name, m.decimals, stored, kind)
	if err != nil {
		return err
	}
	for _, note := range meta.Notes {
		a.note("%s", note)
	}
	file := ipfs.File{Name: "metadata.json", Size: int64(len(meta.JSON)), Open: func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(meta.JSON)), nil }}
	about, err := ipfs.Upload(ctx, token, file)
	if err != nil {
		return err
	}
	a.note("Metadata: ipfs://%s", about.CID)
	if !about.Checked {
		a.note(ipfs.Unchecked, about.CID)
	}

	var manager, reserve, hash, url string
	if m.mutable {
		if url, err = ipfs.Template(about.CID); err != nil {
			return err
		}
		at, err := ipfs.Digest(about.CID)
		if err != nil {
			return err
		}
		manager, reserve = creator.String(), at.String()
	} else {
		url, hash = "ipfs://"+about.CID.String(), string(meta.Hash[:])
	}
	sp, err := d.net.Params(ctx)
	if err != nil {
		return failure(err)
	}
	tx, err := transaction.MakeAssetCreateTxn(creator.String(), nil, sp, m.total, m.decimals, false, manager, reserve, "", "", m.unit, m.name, url+"#arc3", hash)
	if err != nil {
		return err
	}
	tx.Lease = d.lease(m.o.again, tx)
	signed, err := d.propose(ctx, key, m.o, tx)
	if err != nil {
		return err
	}
	if err := d.submit(ctx, signed, true); err != nil {
		return err
	}
	done, _, err := d.net.Algod.PendingTransactionInformation(signed[0].ID()).Do(ctx)
	if err != nil {
		return failure(err)
	}
	fmt.Fprintf(a.out, "Successfully minted the asset %d!\nBrowse your asset at: %s\nCheck transaction status at: %s\n",
		done.AssetIndex, d.link("asset", done.AssetIndex), d.link("transaction", signed[0].ID()))
	return nil
}

// affords reports whether an account can make an asset: 0.1 ALGO of minimum
// balance and the fee.
func affords(info models.Account) error {
	const need = 101_000
	if info.Amount < info.MinBalance+need {
		free := uint64(0)
		if info.Amount > info.MinBalance {
			free = info.Amount - info.MinBalance
		}
		return fmt.Errorf("an asset needs 0.101 ALGO above the minimum balance, and there is %s", algos(free))
	}
	return nil
}
