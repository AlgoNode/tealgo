// Command tealgo-lsp is the language server of TealGo. It speaks the Language
// Server Protocol on standard input and output, writes no files and opens no
// connections. It is a module of its own so that the compiler does not depend
// on the protocol library.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/owenrumney/go-lsp/document"
	"github.com/owenrumney/go-lsp/lsp"
	"github.com/owenrumney/go-lsp/server"
)

// debounce is the pause after an edit before the compiler runs.
const debounce = 100 * time.Millisecond

func main() {
	if len(os.Args) > 1 {
		fmt.Fprintln(os.Stderr, "tealgo-lsp takes no arguments. An editor starts it, see docs/EDITOR.md")
		os.Exit(2)
	}
	h := &handler{open: document.NewStore()}
	if err := newServer(h, h.open).Run(context.Background(), server.RunStdio()); err != nil {
		fmt.Fprintln(os.Stderr, "tealgo-lsp:", err)
		os.Exit(1)
	}
}

// newServer leaves versions, cancellation and clearing of diagnostics to the
// library. The handler only turns one text into its diagnostics.
func newServer(h server.LifecycleHandler, open *document.Store) *server.Server {
	return server.NewServer(h, server.WithDocumentStore(open), server.WithDiagnosticsDebounce(debounce),
		server.WithCompletionOptions(lsp.CompletionOptions{TriggerCharacters: []string{"."}}))
}

type handler struct {
	open *document.Store
	// templates holds the values of -D by file. A key is the file name or the
	// end of its path.
	templates map[string]map[string]string
	avm       int // that of -avm, zero for the default
}

func (h *handler) Initialize(_ context.Context, p *lsp.InitializeParams) (*lsp.InitializeResult, error) {
	var options struct {
		Templates map[string]map[string]string `json:"templates"`
		AVM       int                          `json:"avm"`
	}
	if len(p.InitializationOptions) > 0 {
		if err := json.Unmarshal(p.InitializationOptions, &options); err != nil {
			// The cause could quote a value.
			return nil, errors.New(`initializationOptions need the form {"avm": 13, "templates": {"contract.go": {"NAME": "VALUE"}}} with text values`)
		}
		if options.AVM != 0 && avm.For(options.AVM) == nil {
			return nil, fmt.Errorf("avm in initializationOptions needs one of %v", avm.Versions)
		}
	}
	h.templates, h.avm = options.Templates, options.AVM
	utf16 := lsp.PositionEncodingUTF16 // every client has it
	return &lsp.InitializeResult{Capabilities: lsp.ServerCapabilities{PositionEncoding: &utf16},
		ServerInfo: &lsp.ServerInfo{Name: "tealgo-lsp", Version: compiler.Version}}, nil
}

func (h *handler) Shutdown(context.Context) error { return nil }
