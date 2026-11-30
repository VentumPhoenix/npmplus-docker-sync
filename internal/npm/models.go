package npm

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Meta keys written into every resource this tool owns.
const (
	MetaManagedBy = "managed_by"
	MetaContainer = "managed_container"
	MetaIndex     = "managed_index"
	// MetaContainerID pins the resource to a container id as well as a name,
	// so a renamed container is still recognised as the owner.
	MetaContainerID = "managed_container_id"
	// MetaInstance names the sync instance that created the resource. Several
	// instances can drive one NPM without treating each other's hosts as
	// orphans.
	MetaInstance = "managed_instance"
	MetaPrefix   = "managed_prefix"
	// MetaDirectory is the UI group of a resource. NPMplus keeps it in the
	// meta object rather than in a column of its own, which is why grouping
	// works through the same field this tool already writes its ownership
	// markers into. Upstream nginx-proxy-manager stores the key too, but has
	// no grouping in its UI, so it is treated as an NPMplus-only setting.
	MetaDirectory   = "directory"
	ManagedByValue  = "npmplus-docker-sync"
	CertificateNew  = "new"
	certificateNone = 0
)

// RedthManagedByValue is the ownership marker of Redth/npm-docker-sync, the
// project whose label syntax this tool adopted.
//
// It is deliberately *not* treated as our own: both tools can run against the
// same NPM instance, and silently taking over the other's hosts would have
// them delete each other's work. Migration is explicit (MIGRATE_FROM_REDTH).
const RedthManagedByValue = "npm-docker-sync"

// LegacyManagedByValues are ownership markers written by earlier releases of
// *this* tool. They are still recognised so an upgrade adopts (and re-stamps)
// existing resources instead of orphaning them.
var LegacyManagedByValues = []string{}

// redthMetaKeys are the fields Redth/npm-docker-sync keeps in the meta
// object. They are preserved during a migration so a rollback still finds
// what it wrote.
var redthMetaKeys = []string{"container_id", "sync_instance_id", "npm_url", "created_at"}

// IsManaged reports whether the meta object carries the current ownership
// marker or one of its predecessors.
func IsManaged(m Meta) bool {
	if m.ManagedBy(ManagedByValue) {
		return true
	}
	for _, legacy := range LegacyManagedByValues {
		if m.ManagedBy(legacy) {
			return true
		}
	}
	return false
}

// IsRedth reports whether the resource was created by Redth/npm-docker-sync.
func IsRedth(m Meta) bool { return m.ManagedBy(RedthManagedByValue) }

// OwnedByInstance reports whether a resource of ours belongs to this sync
// instance. A resource without an instance stamp was written by a release
// that did not have them yet and is adopted once; a resource carrying another
// instance's id belongs to that instance and is never touched.
func OwnedByInstance(m Meta, instance string) bool {
	stamped := m.Instance()
	return stamped == "" || instance == "" || stamped == instance
}

// Owner returns the tool named in the ownership marker, "" for a resource
// created by hand.
func Owner(m Meta) string {
	if m == nil {
		return ""
	}
	v, _ := m[MetaManagedBy].(string)
	return v
}

// AdoptMeta carries the foreign bookkeeping of a resource we are taking over
// into the meta we are about to write, so a migration is not a data loss.
func AdoptMeta(desired, live Meta) Meta {
	if live == nil {
		return desired
	}
	if desired == nil {
		desired = Meta{}
	}
	for _, key := range redthMetaKeys {
		if _, taken := desired[key]; taken {
			continue
		}
		if value, ok := live[key]; ok {
			desired[key] = value
		}
	}
	// A resource without a `group` label is not a resource that wants to be
	// ungrouped: the group may well have been picked in the NPMplus UI. Adopt
	// it, or the fingerprint would report a drift the write cannot settle -
	// and every event would move the host back out of its group.
	if _, taken := desired[MetaDirectory]; !taken {
		if value, ok := live[MetaDirectory]; ok {
			desired[MetaDirectory] = value
		}
	}
	return desired
}

// Meta is the free-form meta object attached to every NPM resource. NPM keeps
// its Let's Encrypt settings here; we add our own ownership markers.
type Meta map[string]any

// ManagedBy reports whether the resource carries our ownership marker.
func (m Meta) ManagedBy(value string) bool {
	if m == nil {
		return false
	}
	v, ok := m[MetaManagedBy].(string)
	return ok && v == value
}

// Container returns the container name recorded in the marker, if any.
func (m Meta) Container() string { return m.text(MetaContainer) }

// ContainerID returns the container id recorded in the marker, if any.
func (m Meta) ContainerID() string { return m.text(MetaContainerID) }

// Instance returns the sync instance that created the resource. An empty
// string means the resource predates instance stamping.
func (m Meta) Instance() string { return m.text(MetaInstance) }

// Prefix returns the label namespace the resource was created from.
func (m Meta) Prefix() string { return m.text(MetaPrefix) }

// Directory returns the UI group of the resource, "" for an ungrouped one.
// NPMplus trims the stored value before it groups by it, so this does too.
func (m Meta) Directory() string { return strings.TrimSpace(m.text(MetaDirectory)) }

// SetDirectory records the UI group. An empty name is kept as an empty value
// rather than dropped: "explicitly ungrouped" has to be distinguishable from
// "no group configured", which is what makes clearing one possible at all.
func (m Meta) SetDirectory(group string) {
	if m == nil {
		return
	}
	m[MetaDirectory] = strings.TrimSpace(group)
}

// ClearDirectory removes the group from the meta object, leaving the resource
// as if it had never been grouped by this tool.
func (m Meta) ClearDirectory() { delete(m, MetaDirectory) }

func (m Meta) text(key string) string {
	if m == nil {
		return ""
	}
	v, _ := m[key].(string)
	return v
}

// Access list types. NPMplus replaced NPM's single `access_list_id` with a
// list of ids plus an explicit type; "public" means no access list at all and
// "global" (locations only) means "inherit from the proxy host".
const (
	AccessListPublic = "public"
	AccessListCustom = "custom"
	AccessListGlobal = "global"
)

// AuthRequestGlobal is the forward authentication of a location that inherits
// the one of its proxy host, the default since NPMplus 2026-11.
const AuthRequestGlobal = "global"

// Location modifiers. NPMplus stored the nginx prefix of a custom location
// verbatim, including the trailing space it needs in the generated config,
// and dropped that space in 2026-11. The model keeps the older spelling;
// canonicalLocationType and locationTypeFor translate.
const (
	LocationPrefix = ""
	LocationExact  = "= "
	LocationRegex  = "~ "
	LocationIRegex = "~* "
	LocationPrefer = "^~ "
	LocationNamed  = "@"
)

// canonicalLocationType returns the model's spelling of a location modifier
// as either generation of NPMplus reports it.
func canonicalLocationType(value string) string {
	switch trimmed := strings.TrimSpace(value); trimmed {
	case "=", "~", "~*", "^~":
		return trimmed + " "
	default:
		return trimmed
	}
}

// MaxDescriptionLength is the limit NPMplus puts on `npmplus_description`.
const MaxDescriptionLength = 255

// MaxDirectoryLength is the limit NPMplus puts on a group name: it truncates
// anything longer when it moves the value out of the meta object into a
// column, so a longer name would not survive an upgrade intact.
const MaxDirectoryLength = 255

// XFrameOptionsValue returns the spelling NPMplus expects for a lower case
// x-frame-options value.
func XFrameOptionsValue(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "deny":
		return "DENY"
	case "sameorigin":
		return "SAMEORIGIN"
	default:
		return strings.ToLower(strings.TrimSpace(value))
	}
}

// Location is an optional custom location block of a proxy host.
//
// The npmplus_* fields are unknown to upstream NPM; the per-flavour payload
// structs decide which of them are sent. Three of them are inverted in the
// API - `npmplus_crowdsec_appsec: true` *disables* the AppSec component - so
// the model spells them out as Disable* and the label parser negates them.
// NPMplus renamed two of them to say so in 2026-11; see renamedSwitches.
type Location struct {
	Path           string `json:"path"`
	LocationType   string `json:"location_type"`
	AdvancedConfig string `json:"advanced_config"`
	LocationConfig string `json:"npmplus_location_config,omitempty"`
	ForwardScheme  string `json:"forward_scheme"`
	ForwardHost    string `json:"forward_host"`
	ForwardPort    int    `json:"forward_port"`

	AccessListIDs  []int  `json:"npmplus_access_list_ids,omitempty"`
	AccessListType string `json:"npmplus_access_list_type,omitempty"`
	// AccessListNames are names that still have to be resolved into ids. They
	// never reach the API.
	AccessListNames []string `json:"-"`
	// AccessLists is the expanded relation; see ProxyHost.AccessLists.
	AccessLists []accessListRef `json:"access_lists,omitempty"`

	// Enabled is nil when the server did not report it; a location without
	// the flag is enabled.
	Enabled                  *bool        `json:"npmplus_enabled,omitempty"`
	NoIndex                  Flag         `json:"npmplus_noindex"`
	DisableCrowdsecAppsec    Flag         `json:"npmplus_crowdsec_appsec"`
	DisableRequestBuffering  Flag         `json:"npmplus_proxy_request_buffering"`
	DisableResponseBuffering BufferingOff `json:"npmplus_proxy_response_buffering"`
	UpstreamCompression      Flag         `json:"npmplus_upstream_compression"`
	FancyIndex               Flag         `json:"npmplus_fancyindex"`
	XFrameOptions            string       `json:"npmplus_x_frame_options,omitempty"`
	AuthRequest              string       `json:"npmplus_auth_request,omitempty"`
	AuthRequestUpstream      string       `json:"npmplus_auth_request_upstream,omitempty"`
	// AuthRequestFallback is the location's own auth_request_fallback label,
	// empty when it inherits the host's. It decides what the sync does when
	// NPMplus has no upstream for the forward authentication and never
	// reaches the API.
	AuthRequestFallback string `json:"-"`

	renamedSwitches
}

// renamedSwitches are the names NPMplus gave two of the inverted switches in
// 2026-11. They are read into the model's own fields when a resource is
// decoded and never kept here.
type renamedSwitches struct {
	RenamedCrowdsecAppsec   *Flag `json:"npmplus_disable_crowdsec_appsec,omitempty"`
	RenamedRequestBuffering *Flag `json:"npmplus_disable_proxy_request_buffering,omitempty"`
}

// fold moves the renamed switches into the fields of the model.
func (r *renamedSwitches) fold(crowdsec, requestBuffering *Flag) {
	if r.RenamedCrowdsecAppsec != nil {
		*crowdsec = *r.RenamedCrowdsecAppsec
	}
	if r.RenamedRequestBuffering != nil {
		*requestBuffering = *r.RenamedRequestBuffering
	}
	*r = renamedSwitches{}
}

// UnmarshalJSON reads a location under the column names of either generation
// of NPMplus. Since the end of 2026-11 the location's advanced config comes as
// npmplus_location_config and its enabled flag as enabled; a location without
// an advanced_config but with an npmplus_location_config is one of those.
func (l *Location) UnmarshalJSON(data []byte) error {
	type plain Location
	if err := json.Unmarshal(data, (*plain)(l)); err != nil {
		return err
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(data, &keys); err != nil {
		return err
	}
	_, advanced := keys[fieldLocationAdvanced]
	if _, renamed := keys[fieldLocationConfig]; renamed && !advanced {
		l.AdvancedConfig, l.LocationConfig = l.LocationConfig, ""
	}
	if raw, ok := keys[fieldLocationEnabled]; ok && l.Enabled == nil {
		var enabled Flag
		if err := json.Unmarshal(raw, &enabled); err != nil {
			return fmt.Errorf("location enabled: %w", err)
		}
		on := bool(enabled)
		l.Enabled = &on
	}
	return nil
}

// normalize brings a location as the server reports it into the model's
// spelling, whichever generation of NPMplus returned it.
func (l *Location) normalize() {
	l.fold(&l.DisableCrowdsecAppsec, &l.DisableRequestBuffering)
	l.LocationType = canonicalLocationType(l.LocationType)
	l.AccessListIDs, l.AccessLists = idsOf(l.AccessListIDs, l.AccessLists), nil
}

// stripPlus removes the NPMplus-only settings of a location block.
func (l *Location) stripPlus() {
	l.LocationType = ""
	l.LocationConfig = ""
	l.AccessListIDs = nil
	l.AccessListType = ""
	l.NoIndex = false
	l.DisableCrowdsecAppsec = false
	l.DisableRequestBuffering = false
	l.DisableResponseBuffering = false
	l.UpstreamCompression = false
	l.FancyIndex = false
	l.XFrameOptions = ""
	l.AuthRequest = ""
	l.AuthRequestUpstream = ""
}

// cleanForwardOptions applies the rules NPMplus enforces on a host and on each
// of its locations (internalProxyHost.cleanForwardOptions): a switch that does
// nothing for the scheme or the combination is cleared. NPMplus first cleared
// such switches itself, its newer request schema refuses them outright - so
// requests leave them out, and the fingerprint applies the same rules to what
// an older server stored as sent.
func (l *Location) cleanForwardOptions() {
	scheme := strings.ToLower(l.ForwardScheme)
	if scheme == "" {
		scheme = "http"
	}
	if scheme != "empty" {
		if scheme != "http" && scheme != "https" {
			l.DisableRequestBuffering = false
			l.DisableResponseBuffering = false
		}
		if scheme == "path" {
			l.UpstreamCompression = false
		} else {
			l.FancyIndex = false
		}
	}
	if !l.DisableCrowdsecAppsec {
		l.DisableRequestBuffering = false
	}
	// "global" is a location inheriting the integration of its host.
	if auth := strings.TrimSpace(l.AuthRequest); auth == "" || auth == "none" || auth == AuthRequestGlobal {
		l.AuthRequestUpstream = ""
	}
}

// IsEnabled reports whether the location is active.
func (l Location) IsEnabled() bool { return l.Enabled == nil || *l.Enabled }

// accessListType returns the location's access list type, defaulting to
// "global" (inherit the proxy host's setting).
func (l Location) accessListType() string {
	if l.AccessListType != "" {
		return l.AccessListType
	}
	if len(l.AccessListIDs) > 0 {
		return AccessListCustom
	}
	return AccessListGlobal
}

// Certificate mirrors the `/api/nginx/certificates` resource.
//
// NPMplus stores client CAs in the same collection (provider "mtls"); they
// are not server certificates, which is why the provider is decoded too.
type Certificate struct {
	ID          int      `json:"id"`
	Provider    string   `json:"provider"`
	NiceName    string   `json:"nice_name"`
	DomainNames []string `json:"domain_names"`
	ExpiresOn   string   `json:"expires_on"`
	// IsDeleted is NPM's soft-delete marker, serialised as 0/1.
	IsDeleted Flag `json:"is_deleted"`
}

// AccessList mirrors `/api/nginx/access-lists`. Only the identity is needed:
// labels reference a list by name and the sync resolves it into an id.
type AccessList struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// CertificateID models NPM's polymorphic certificate_id field: responses
// return a number, while create/update payloads may carry the string "new"
// to request a fresh Let's Encrypt certificate.
type CertificateID struct {
	ID  int
	New bool
}

// NewCertificate returns a CertificateID requesting a new LE certificate.
func NewCertificate() CertificateID { return CertificateID{New: true} }

// CertificateRef returns a CertificateID pointing at an existing certificate.
func CertificateRef(id int) CertificateID { return CertificateID{ID: id} }

// IsZero reports whether no certificate is attached at all.
func (c CertificateID) IsZero() bool { return !c.New && c.ID == certificateNone }

// String implements fmt.Stringer.
func (c CertificateID) String() string {
	if c.New {
		return CertificateNew
	}
	return strconv.Itoa(c.ID)
}

// MarshalJSON emits either a number or the literal string "new".
func (c CertificateID) MarshalJSON() ([]byte, error) {
	if c.New {
		return json.Marshal(CertificateNew)
	}
	return json.Marshal(c.ID)
}

// UnmarshalJSON accepts numbers, numeric strings, "new", null and "".
func (c *CertificateID) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || string(data) == "null" {
		*c = CertificateID{}
		return nil
	}
	if data[0] == '"' {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		switch strings.ToLower(strings.TrimSpace(s)) {
		case "", "0", "none":
			*c = CertificateID{}
		case CertificateNew:
			*c = CertificateID{New: true}
		default:
			id, err := strconv.Atoi(s)
			if err != nil {
				return fmt.Errorf("certificate_id: %q is neither a number nor %q", s, CertificateNew)
			}
			*c = CertificateID{ID: id}
		}
		return nil
	}
	var id int
	if err := json.Unmarshal(data, &id); err != nil {
		return fmt.Errorf("certificate_id: %w", err)
	}
	*c = CertificateID{ID: id}
	return nil
}

// Flag models NPM's "enabled" field which is a number in some versions and a
// boolean in others.
type Flag bool

// MarshalJSON always writes a boolean, which every NPM version accepts.
func (f Flag) MarshalJSON() ([]byte, error) { return json.Marshal(bool(f)) }

// UnmarshalJSON accepts true/false, 1/0 and "1"/"0".
func (f *Flag) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	switch string(data) {
	case "", "null":
		*f = false
		return nil
	case "true", "1", `"1"`, `"true"`:
		*f = true
		return nil
	case "false", "0", `"0"`, `"false"`:
		*f = false
		return nil
	}
	var b bool
	if err := json.Unmarshal(data, &b); err != nil {
		return fmt.Errorf("enabled: %w", err)
	}
	*f = Flag(b)
	return nil
}

// BufferingOff models NPMplus' `npmplus_proxy_response_buffering`. It was a
// switch that turns the buffering off until 2026-11 and is a mode since:
// on, ram_only or off, each as "_auto" (the upstream may override it with
// X-Accel-Buffering, which is what the switch did) or "_forced".
//
// Labels only know on and off, so that is all the model keeps; every "off"
// mode decodes to true and everything else to false.
type BufferingOff bool

// Response buffering modes written to a server that knows them.
const (
	bufferingOn  = "on_auto"
	bufferingOff = "off_auto"
)

// MarshalJSON writes the switch, which keeps the fingerprint independent of
// the server's generation; requests go through responseBufferingFor.
func (b BufferingOff) MarshalJSON() ([]byte, error) { return json.Marshal(bool(b)) }

// UnmarshalJSON accepts the switch in every spelling Flag does, and the modes.
func (b *BufferingOff) UnmarshalJSON(data []byte) error {
	var mode string
	if json.Unmarshal(data, &mode) == nil && strings.Contains(mode, "_") {
		*b = BufferingOff(strings.HasPrefix(mode, "off_"))
		return nil
	}
	var flag Flag
	if err := flag.UnmarshalJSON(data); err != nil {
		return fmt.Errorf("response buffering: %w", err)
	}
	*b = BufferingOff(flag)
	return nil
}

// ProxyProtocolLevel is NPMplus' `npmplus_proxy_protocol_forwarding`. The two
// generations of NPMplus disagree about its type: older ones declare an
// integer with the enum [0, 1, 2] (off, v1, v2), while 2.15.1 declares a
// boolean - it still coerces 0 and 1 on the way in, rejects 2 with
// "must be boolean", and reports the stored value back as true/false.
//
// Decoding therefore has to accept both shapes; encoding stays numeric,
// because that is what both generations take.
type ProxyProtocolLevel int

// MarshalJSON writes the numeric form.
func (p ProxyProtocolLevel) MarshalJSON() ([]byte, error) { return json.Marshal(int(p)) }

// UnmarshalJSON accepts 0/1/2, true/false and their string spellings.
func (p *ProxyProtocolLevel) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	switch string(data) {
	case "", "null":
		*p = 0
		return nil
	case "true", `"true"`:
		*p = 1
		return nil
	case "false", `"false"`:
		*p = 0
		return nil
	}
	var n int
	if err := json.Unmarshal(data, &n); err == nil {
		*p = ProxyProtocolLevel(n)
		return nil
	}
	var str string
	if err := json.Unmarshal(data, &str); err == nil {
		parsed, convErr := strconv.Atoi(strings.TrimSpace(str))
		if convErr != nil {
			return fmt.Errorf("npmplus_proxy_protocol_forwarding: %q is neither a number nor a boolean", str)
		}
		*p = ProxyProtocolLevel(parsed)
		return nil
	}
	return fmt.Errorf("npmplus_proxy_protocol_forwarding: cannot read %s", data)
}

// tokenResponse is the payload returned by POST /api/tokens. Standard NPM
// returns the JWT here; NPMplus sets an httpOnly cookie instead and may
// return an empty body.
type tokenResponse struct {
	Token   string   `json:"token"`
	Expires flexTime `json:"expires"`
}

// flexTime parses the different shapes NPM used for `expires` over the
// years: RFC3339 strings, unix seconds and unix milliseconds.
type flexTime struct{ time.Time }

func (t *flexTime) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || string(data) == "null" || string(data) == `""` {
		t.Time = time.Time{}
		return nil
	}
	if data[0] == '"' {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.000Z", "2006-01-02 15:04:05"} {
			if parsed, err := time.Parse(layout, s); err == nil {
				t.Time = parsed
				return nil
			}
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			t.Time = fromUnix(n)
			return nil
		}
		return fmt.Errorf("expires: cannot parse %q", s)
	}
	var n json.Number
	if err := json.Unmarshal(data, &n); err != nil {
		return fmt.Errorf("expires: %w", err)
	}
	i, err := n.Int64()
	if err != nil {
		return fmt.Errorf("expires: %w", err)
	}
	t.Time = fromUnix(i)
	return nil
}

// fromUnix treats large values as milliseconds and small ones as seconds.
func fromUnix(n int64) time.Time {
	const millisThreshold = 1e11
	if n > millisThreshold {
		return time.UnixMilli(n).UTC()
	}
	return time.Unix(n, 0).UTC()
}

// apiError is the error envelope used by NPM.
type apiError struct {
	Error struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// NormalizeDomains lowercases, trims and sorts domain names so two resources
// can be compared deterministically.
func NormalizeDomains(domains []string) []string {
	out := make([]string, 0, len(domains))
	seen := make(map[string]struct{}, len(domains))
	for _, d := range domains {
		d = strings.ToLower(strings.TrimSpace(d))
		d = strings.TrimSuffix(d, ".")
		if d == "" {
			continue
		}
		if _, dup := seen[d]; dup {
			continue
		}
		seen[d] = struct{}{}
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}

// fingerprint hashes any canonical shape with SHA-256. Only configuration
// relevant fields must be passed in; server-side fields such as ids and
// timestamps are deliberately excluded by the callers.
func fingerprint(shape any) string {
	payload, err := json.Marshal(shape)
	if err != nil {
		// Cannot happen for the flat shapes used here; degrade safely.
		return ""
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

// ownership extracts the marker fields shared by every fingerprint shape.
func ownership(m Meta) (managedBy, container string, index int, instance string) {
	if m == nil {
		return "", "", 0, ""
	}
	managedBy, _ = m[MetaManagedBy].(string)
	container, _ = m[MetaContainer].(string)
	instance, _ = m[MetaInstance].(string)
	switch v := m[MetaIndex].(type) {
	case int:
		index = v
	case float64: // JSON round-trip
		index = int(v)
	}
	return managedBy, container, index, instance
}

// ---------------------------------------------------------------------------
// Ports
// ---------------------------------------------------------------------------

// Port models the polymorphic port fields of the stream resource. Upstream NPM
// types `incoming_port` and `forwarding_port` as integers, NPMplus types them
// as strings and additionally accepts a range ("8080-8090") for the incoming
// port and "$server_port" for the forwarded one.
//
// The raw text is preserved so a foreign stream that uses one of the NPMplus
// forms still round-trips and keeps a stable identity.
type Port struct{ raw string }

// PortOf returns a Port for a plain port number. The zero value means unset.
func PortOf(n int) Port {
	if n == 0 {
		return Port{}
	}
	return Port{raw: strconv.Itoa(n)}
}

// PortText returns a Port for one of the textual forms NPMplus allows.
func PortText(s string) Port { return Port{raw: strings.TrimSpace(s)} }

// String returns the port in its textual form ("" when unset).
func (p Port) String() string { return p.raw }

// Int returns the numeric value, or 0 for an unset or non-numeric port such as
// a range or "$server_port".
func (p Port) Int() int {
	n, err := strconv.Atoi(p.raw)
	if err != nil {
		return 0
	}
	return n
}

// IsZero reports whether no port is set.
func (p Port) IsZero() bool { return p.raw == "" }

// MarshalJSON emits a number for numeric ports and a string otherwise, which
// matches what both flavours return. Request bodies do not use this: the
// per-flavour payload structs pick the type the server's schema demands.
func (p Port) MarshalJSON() ([]byte, error) {
	if n := p.Int(); n > 0 {
		return json.Marshal(n)
	}
	return json.Marshal(p.raw)
}

// UnmarshalJSON accepts both the integer (NPM) and the string (NPMplus) form.
func (p *Port) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || string(data) == "null" {
		*p = Port{}
		return nil
	}
	if data[0] == '"' {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return fmt.Errorf("port: %w", err)
		}
		*p = Port{raw: strings.TrimSpace(s)}
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(data, &n); err != nil {
		return fmt.Errorf("port: %w", err)
	}
	*p = Port{raw: n.String()}
	return nil
}
