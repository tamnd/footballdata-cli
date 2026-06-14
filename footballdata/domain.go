package footballdata

import (
	"context"
	"strings"

	"github.com/tamnd/any-cli/kit"
	"github.com/tamnd/any-cli/kit/errs"
)

// domain.go exposes footballdata as a kit Domain: a driver that a multi-domain
// host (ant) enables with a single blank import,
//
//	import _ "github.com/tamnd/footballdata-cli/footballdata"
//
// exactly as a database/sql program enables a driver with `import _
// "github.com/lib/pq"`. The init below registers it; the host then dereferences
// footballdata:// URIs by routing to the operations Register installs. The same
// Domain also builds the standalone footballdata binary (see cli.NewApp), so the
// binary and a host share one source of truth.
func init() { kit.Register(Domain{}) }

// Domain is the footballdata driver. It carries no state; the per-run client is
// built by the factory Register hands kit.
type Domain struct{}

// Info describes the scheme, the hostnames a pasted link is matched against, and
// the identity reused for the binary's help and version.
func (Domain) Info() kit.DomainInfo {
	return kit.DomainInfo{
		Scheme: "footballdata",
		Hosts:  []string{Host},
		Identity: kit.Identity{
			Binary: "footballdata",
			Short:  "A command line for football-data.org.",
			Long: `A command line for football-data.org.

footballdata reads public football data over plain HTTPS, shapes it into
clean records, and prints output that pipes into the rest of your tools.
An optional API token gives higher rate limits (register free at football-data.org).`,
			Site: "https://football-data.org",
			Repo: "https://github.com/tamnd/footballdata-cli",
		},
	}
}

// Register installs the client factory and every operation onto app.
func (Domain) Register(app *kit.App) {
	app.SetClient(newClient)

	// competitions: list all available competitions
	kit.Handle(app, kit.OpMeta{
		Name:    "competitions",
		Group:   "read",
		List:    true,
		Summary: "List available football competitions",
	}, listCompetitions)

	// matches: get matches for a competition
	kit.Handle(app, kit.OpMeta{
		Name:    "matches",
		Group:   "read",
		List:    true,
		Summary: "Get matches for a competition",
		Args:    []kit.Arg{{Name: "competition", Help: "competition code (e.g. WC, CL, EC)"}},
	}, listMatches)
}

// newClient builds the client from the host-resolved config.
func newClient(_ context.Context, cfg kit.Config) (any, error) {
	c := NewClient()
	if cfg.UserAgent != "" {
		c.cfg.UserAgent = cfg.UserAgent
	}
	if cfg.Rate > 0 {
		c.cfg.Rate = cfg.Rate
	}
	if cfg.Retries > 0 {
		c.cfg.Retries = cfg.Retries
	}
	if cfg.Timeout > 0 {
		c.http.Timeout = cfg.Timeout
	}
	return c, nil
}

// --- inputs ---

type competitionsInput struct {
	Area   string  `kit:"flag" help:"filter by area name (e.g. Europe, World)"`
	Limit  int     `kit:"flag,inherit" help:"max results"`
	Token  string  `kit:"flag" help:"API token for higher rate limits"`
	Client *Client `kit:"inject"`
}

type matchesInput struct {
	Competition string  `kit:"arg" help:"competition code (e.g. WC, CL, EC)"`
	Matchday    int     `kit:"flag" help:"matchday number (default: all)"`
	Limit       int     `kit:"flag,inherit" help:"max results"`
	Token       string  `kit:"flag" help:"API token for higher rate limits"`
	Client      *Client `kit:"inject"`
}

// --- handlers ---

func listCompetitions(ctx context.Context, in competitionsInput, emit func(*Competition) error) error {
	if in.Token != "" {
		in.Client.cfg.Token = in.Token
	}
	comps, err := in.Client.Competitions(ctx, in.Area, in.Limit)
	if err != nil {
		return mapErr(err)
	}
	for _, c := range comps {
		if err := emit(c); err != nil {
			return err
		}
	}
	return nil
}

func listMatches(ctx context.Context, in matchesInput, emit func(*Match) error) error {
	if in.Token != "" {
		in.Client.cfg.Token = in.Token
	}
	matches, err := in.Client.Matches(ctx, in.Competition, in.Matchday, in.Limit)
	if err != nil {
		return mapErr(err)
	}
	for _, m := range matches {
		if err := emit(m); err != nil {
			return err
		}
	}
	return nil
}

// --- Resolver: pure string functions, network-free ---

// Classify turns any accepted input into the canonical (type, id).
func (Domain) Classify(input string) (uriType, id string, err error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return "", "", errs.Usage("empty footballdata reference")
	}
	// treat as competition code or path
	id = strings.ToUpper(strings.Trim(input, "/"))
	return "competition", id, nil
}

// Locate is the inverse: the live https URL for a (type, id).
func (Domain) Locate(uriType, id string) (string, error) {
	switch uriType {
	case "competition":
		return BaseURL + "/competitions/" + id, nil
	default:
		return "", errs.Usage("footballdata has no resource type %q", uriType)
	}
}

// mapErr converts a library error into the kit error kind that carries the right
// exit code.
func mapErr(err error) error {
	return err
}
