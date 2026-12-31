package mcp

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/markphelps/optional"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xbapps/xbvr/pkg/config"
)

const serverVersion = "0.1.0" // TODO: wire to common.CurrentVersion

const (
	defaultLimit = 100
	maxLimit     = 1000000
)

// ListOutput is shared by all list-style tools.
type ListOutput struct {
	Total       int              `json:"total"`
	Offset      int              `json:"offset,omitempty"`
	Limit       int              `json:"limit,omitempty"`
	HasMore     bool             `json:"has_more"`
	Items       []map[string]any `json:"items"`
	ResponseMsg string           `json:"response_msg,omitempty"`
}

// Deps is the seam between the MCP layer and the rest of xbvr.
// A nil field means the corresponding tool is not registered.
type Deps struct {
	ListScenes                      SceneLister
	GetSceneFilters                 SceneFiltersLister
	SetSceneFlags                   SceneFlagSetter
	SetSceneRating                  SceneRatingSetter
	SetSceneTag                     SceneTagSetter
	BleveSearchScene                SceneBleveSearcher
	ListActors                      ActorLister
	GetActorFilters                 ActorFiltersLister
	SetActorFlags                   ActorFlagSetter
	ListFiles                       FileLister
	MatchFile                       FileMatcher
	ListSites                       SiteLister
	ListVolumes                     VolumeLister
	ScanVolumes                     VolumeScanner
	ScrapSites                      SiteScraper
	ListPlaylists                   PlaylistLister
	ListActorExternalReferences     ActorExternalReferencesLister
	ListSceneExternalReferences     SceneExternalReferencesLister
	LookupStashDBExternalReferences StashDBExternalReferencesLookup
	UnlinkExternalReference         ExternalReferenceUnlinker
	LinkSceneToStashDB              StashDBSceneLinker
	LinkActorToStashDB              StashDBActorLinker
	RefreshStashDBPerformer         StashDBPerformerRefresher
	ListTags                        TagLister
	EditTagGroup                    TagGroupEditor
	UpdateTagGroupScenes            TagGroupScenesUpdater
	GetActorLinks                   ActorLinksReader
	EditAka                         AkaEditor

	Allow func(tool string, readOnly bool) error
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

	// Build the input schema here rather than letting the SDK infer it, so the
	// enum types in enumSchemas are published with their allowed values.
	if t.InputSchema == nil {
		schema, err := jsonschema.For[In](enumSchemas)
		if err != nil {
			panic(fmt.Sprintf("mcp: input schema for tool %s: %v", name, err))
		}
		t.InputSchema = schema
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
			Instructions: "Query an XBVR library: Allows searching and some updating of Scenes, Actors, Files, Tag Groups and Actor Akas",
		},
	)
	s.AddReceivingMiddleware(logRequests)
	registerSceneTools(s, d)
	registerFileTools(s, d)
	registerActorTools(s, d)
	registerSiteTools(s, d)
	registerTaskTools(s, d)
	registerVolumeTools(s, d)
	registerPlaylistTools(s, d)
	registerExternalReferenceTools(s, d)
	registerTagTools(s, d)
	registerAkaTools(s, d)
	return s
}

func logRequests(next sdk.MethodHandler) sdk.MethodHandler {
	return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
		start := time.Now()
		res, err := next(ctx, method, req)
		if !config.Config.Advanced.McpEnableLogging {
			return res, err
		}

		tool := ""
		var args json.RawMessage
		if ctr, ok := req.(*sdk.CallToolRequest); ok {
			tool = ctr.Params.Name
			args = ctr.Params.Arguments
		}

		log.Infof("mcp rpc: method=%s tool=%s dur=%s err=%v arguments %s",
			method, tool, time.Since(start), err, args)
		return res, err
	}
}

// Handler returns an http.Handler to mount at /mcp.
// enabled is evaluated on every request, so the switch can change at runtime.
func Handler(d Deps, allowedOrigins []string, enabled func() bool) http.Handler {
	srv := New(d)
	h := sdk.NewStreamableHTTPHandler(
		func(*http.Request) *sdk.Server { return srv },
		&sdk.StreamableHTTPOptions{Stateless: true},
	)
	tokens := func() string {
		return config.Config.Advanced.McpToken
	}
	return enabledGuard(enabled, originGuard(allowedOrigins, authGuard(tokens, withCalledAddr(h))))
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

func authGuard(token func() string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		want := token()
		if want == "" { // empty means auth disabled
			next.ServeHTTP(w, r)
			return
		}
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || !tokenMatches(got, want) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="xbvr-mcp"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func tokenMatches(presented, stored string) bool {
	a := sha256.Sum256([]byte(presented))
	b := sha256.Sum256([]byte(stored))
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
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
	Host      string // http(s):// and the host as sent by the client (r.Host), may include port
	LocalAddr string // the actual listener address that accepted the connection
}

func withCalledAddr(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// a reverse proxy sets X-Forwarded-Proto, same as getProto in the api package
		proto := r.Header.Get("X-Forwarded-Proto")
		if proto == "" {
			proto = "http"
		}
		ca := CalledAddr{Host: proto + "://" + r.Host}
		if la, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
			ca.LocalAddr = la.String()
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, ca)))
	})
}

// ---- Helpers ----
func getXbvrUrl(defaultHost string) string {
	if config.Config.Advanced.McpAlternateUrl != "" {
		return strings.Trim(config.Config.Advanced.McpAlternateUrl, "/")
	}
	return defaultHost
}
func clampPaging(limit, offset *int, defaultlimit int) (int, int) {
	l, o := defaultlimit, 0
	if limit != nil {
		l = *limit
	}
	if offset != nil {
		o = *offset
	}
	if l < 1 {
		l = defaultlimit
	}
	if l > maxLimit {
		l = maxLimit
	}
	if o < 0 {
		o = 0
	}
	return l, o
}

// groupSelector returns a func reporting whether a filter group was requested,
// either by name or with "all".
func groupSelector[T ~string](groups []T) func(T) bool {
	all := slices.Contains(groups, T("all"))
	return func(g T) bool {
		return all || slices.Contains(groups, g)
	}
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
	Done        bool   `default:"true" json:"done"`
	Returncode  int    `default:"0" json:"returncode"`
	ResponseMsg string `default:"0" json:"response_msg"`
}

// parseOptDate returns the zero time for an empty value (field omitted).
func parseOptDate(name, v string) (time.Time, error) {
	if v == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.DateOnly, v) // "2006-01-02"; rejects 2026-13-45 and 2026-02-30
	if err != nil {
		return time.Time{}, fmt.Errorf("%s must be a valid date in YYYY-MM-DD format, got %q", name, v)
	}
	return t, nil
}

func checkDateRange(fromName, from, toName, to string) error {
	f, err := parseOptDate(fromName, from)
	if err != nil {
		return err
	}
	t, err := parseOptDate(toName, to)
	if err != nil {
		return err
	}
	if !f.IsZero() && !t.IsZero() && f.After(t) {
		return fmt.Errorf("%s (%s) must not be after %s (%s)", fromName, from, toName, to)
	}
	return nil
}

// common routines for merging playlists
// "Unset" means: empty string, empty slice, or nil pointer.
func pickStr[T ~string](a, b T) T {
	if a != "" {
		return a
	}
	return b
}

func pickSlice(a, b []string) []string {
	if len(a) > 0 {
		return a
	}
	return b
}

func pickPtr[T any](a, b *T) *T {
	if a != nil {
		return a
	}
	return b
}
