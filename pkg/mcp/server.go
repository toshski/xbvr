package mcp

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/markphelps/optional"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xbapps/xbvr/pkg/config"
)

const serverVersion = "0.1.0" // TODO: wire to common.CurrentVersion

const (
	defaultLimit = 99999
	maxLimit     = 99999
)

// ListOutput is shared by all list-style tools.
type ListOutput struct {
	Total   int              `json:"total"`
	Offset  int              `json:"offset"`
	Limit   int              `json:"limit"`
	HasMore bool             `json:"has_more"`
	Items   []map[string]any `json:"items"`
}

// Deps is the seam between the MCP layer and the rest of xbvr.
// A nil field means the corresponding tool is not registered.
type Deps struct {
	ListScenes      SceneLister
	GetSceneFilters SceneFiltersLister
	SetSceneFlags   SceneFlagSetter
	ListActors      ActorLister
	GetActorFilters ActorFiltersLister
	SetActorFlags   ActorFlagSetter
	ListFiles       FileLister
	MatchFile       FileMatcher
	Allow           func(tool string, readOnly bool) error
}

func addTool[In, Out any](s *sdk.Server, d Deps, t *sdk.Tool, h sdk.ToolHandlerFor[In, Out]) {
	name := t.Name
	ro := t.Annotations != nil && t.Annotations.ReadOnlyHint
	disableToolList := config.Config.Advanced.McpUpdateTools
	if !ro && !strings.Contains(disableToolList, name) {
		if disableToolList == "" {
			disableToolList = name
		} else {
			disableToolList = disableToolList + "," + name
		}
		config.Config.Advanced.McpUpdateTools = disableToolList
		config.SaveConfig()
	}

	sdk.AddTool(s, t, func(ctx context.Context, req *sdk.CallToolRequest, in In) (*sdk.CallToolResult, Out, error) {
		if d.Allow != nil {
			if err := d.Allow(name, ro); err != nil {
				var zero Out
				return nil, zero, err // SDK turns this into an IsError result the model can read
			}
		}
		return h(ctx, req, in)
	})
}

// New builds the MCP server and registers every tool whose dependency is set.
func New(d Deps) *sdk.Server {

	s := sdk.NewServer(
		&sdk.Implementation{Name: "xbvr", Version: serverVersion},
		&sdk.ServerOptions{
			Instructions: "Query an XBVR library: Allows searching and some updating of Scenes, Actors and Files",
		},
	)
	registerSceneTools(s, d)
	registerFileTools(s, d)
	registerActorTools(s, d)
	return s
}

// Handler returns an http.Handler to mount at /mcp.
// enabled is evaluated on every request, so the switch can change at runtime.
func Handler(d Deps, allowedOrigins []string, enabled func() bool) http.Handler {
	srv := New(d)
	h := sdk.NewStreamableHTTPHandler(
		func(*http.Request) *sdk.Server { return srv },
		&sdk.StreamableHTTPOptions{Stateless: true},
	)
	return enabledGuard(enabled, originGuard(allowedOrigins, withCalledAddr(h)))
}

// enabledGuard short-circuits all requests while the MCP switch is off.
func enabledGuard(enabled func() bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if enabled != nil && !enabled() {
			w.Header().Set("Retry-After", "60")
			http.Error(w, "MCP endpoint disabled, enable in XBVR Options/Advanced/MCP Server", http.StatusServiceUnavailable)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// originGuard rejects cross-origin browser requests (DNS-rebinding protection).
// Non-browser MCP clients send no Origin header and pass straight through.
func originGuard(allowed []string, next http.Handler) http.Handler {
	ok := make(map[string]struct{}, len(allowed))
	for _, a := range allowed {
		ok[a] = struct{}{}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if o := r.Header.Get("Origin"); o != "" {
			u, err := url.Parse(o)
			_, listed := ok[o]
			if err != nil || (u.Host != r.Host && !listed) {
				http.Error(w, "forbidden origin", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

type ctxKey struct{}
type CalledAddr struct {
	Host      string // as sent by the client (r.Host), may include port
	LocalAddr string // the actual listener address that accepted the connection
}

func withCalledAddr(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ca := CalledAddr{Host: r.Host}
		if la, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
			ca.LocalAddr = la.String()
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, ca)))
	})
}

// ---- Helpers ----

func clampPaging(limit, offset *int) (int, int) {
	l, o := defaultLimit, 0
	if limit != nil {
		l = *limit
	}
	if offset != nil {
		o = *offset
	}
	if l < 1 {
		l = defaultLimit
	}
	if l > maxLimit {
		l = maxLimit
	}
	if o < 0 {
		o = 0
	}
	return l, o
}
func optStr(s string) optional.String {
	if s == "" {
		return optional.String{}
	}
	return optional.NewString(s)
}

func optStrs(in []string) []optional.String {
	if len(in) == 0 {
		return nil
	}
	out := make([]optional.String, 0, len(in))
	for _, s := range in {
		out = append(out, optional.NewString(s))
	}
	return out
}

func optBool(b *bool) optional.Bool {
	if b == nil {
		return optional.Bool{}
	}
	return optional.NewBool(*b)
}
func optInt(i *int) optional.Int {
	if i == nil {
		return optional.Int{}
	}
	return optional.NewInt(*i)
}
func optIntDefault(i *int, d int) optional.Int {
	if i == nil {
		o := optional.Int{}
		o.Set(d)
		return o
	}
	return optional.NewInt(*i)
}
func optFloat64(f *float64) optional.Float64 {
	if f == nil {
		return optional.Float64{}
	}
	return optional.NewFloat64(*f)
}
func optFloat64Default(f *float64, d float64) optional.Float64 {
	if f == nil {
		o := optional.Float64{}
		o.Set(d)
		return o
	}
	return optional.NewFloat64(*f)
}

type GenericResponse struct {
	Done       bool `default:"true" json:"done"`
	Returncode int  `default:"0" json:"returncode"`
}
