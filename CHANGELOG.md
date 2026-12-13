# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Security

- `golang.org/x/net` 0.64.0: IDNA processing no longer spends unbounded CPU on
  an overlong, invalid host name (GO-2026-7051).
- GO-2026-7067, a Swarm overlay network bug in the Docker daemon, is reported
  for the whole `github.com/docker/docker` module but cannot be reached from a
  client that runs no daemon and joins no network; it is listed with that
  reason in `.govulncheck-allow`.

## [1.2.0] - 2026-12-13

New, all opt-in: mTLS client verification and stream certificates on NPMplus,
upstream modes for NPM on another machine, and waiting for healthy containers.
Coming from 1.1.x: nothing to do.

### Added

- **NPMplus mTLS client verification (`client_ca`, `client_ca_optional`,
  `client_ca_bypass_auth`).** A proxy host, redirection, 404 host or stream can
  verify the certificate its clients present against a certificate whose
  provider is `mtls`, picked by id, domain or `name:<nice name>`.
  `client_ca_optional` serves a client without a valid CA certificate instead
  of refusing it at the TLS layer; `client_ca_bypass_auth` (proxy only) lets
  such a client through to `auth_request`. The combinations the NPMplus schema
  refuses - a switch without a client CA, a bypass without an optional
  verification or an authentication to bypass to, verification without TLS -
  are rejected at parse time with an error naming the label. The fields exist
  only where the server's schema lists them: upstream NPM and older NPMplus
  releases leave them out and get a warning, and a client CA named in the
  labels is resolved like any other certificate.
- **Certificate requests for streams (`certificate: new`, `npm.stream.domains`).**
  A stream can request a Let's Encrypt certificate where the NPMplus schema
  admits `"new"` beside the id; `domains` names the certificates the DNS-01
  challenge covers, with the same `letsencrypt` labels as a proxy host. A
  server that does not announce the feature refuses the request with an error
  naming it instead of sending a shape it would reject.
- **Upstream modes (`NPM_UPSTREAM_MODE`).** `auto` (the default) keeps the
  historic behaviour - container IP, or container name with
  `RESOLVE_CONTAINER_IP=false`. `name` pins the container name. `host` is for
  NPM on another machine: the upstream becomes the Docker host - `NPM_HOST_IP`
  when set, otherwise the gateway of the container's network - and the port
  the container publishes on, with an error naming a container port that is
  not published. An explicit `forward_host` label still wins, and the legacy
  `resolve_ip` label overrides the mode per container. `NPM_UPSTREAM_MODE`
  and `RESOLVE_CONTAINER_IP` are mutually exclusive and rejected together at
  start-up; nothing changes for existing configurations.
- **Containers with a healthcheck are published once they are healthy
  (`NPM_WAIT_HEALTHY`).** A container that is still `starting` or already
  `unhealthy` is held back: nothing of it is created, and nothing existing is
  reconfigured or toggled until Docker reports it `healthy`. Containers
  without a healthcheck - and containers whose health cannot be read through
  a filtered socket proxy, which the tool warns about once - are never held
  back. Health transitions arrive as Docker events when the option is on and
  are picked up by the periodic resync as well.

### Fixed

- **A stream that also forwards UDP no longer sends `certificate_id` to
  NPMplus.** The development branch now requires the field to be `null` on
  such a stream, while the released versions type it as a plain integer and
  reject `null` - no value satisfies both. The field is optional in every
  schema, so the tool leaves it out and the server applies its own
  "no certificate" default. TCP streams, including the ones with a
  certificate, keep sending the integer, which both generations accept. The
  weekly API schema drift check found the upstream change before it reached a
  release.

## [1.1.2] - 2026-11-30

### Fixed

- **Proxy hosts with custom locations are written again on the NPMplus
  development branch.** It renamed two columns of a location: `npmplus_enabled`
  is now `enabled`, and the location's `advanced_config` is now
  `npmplus_location_config`. Every create and update of a host with a location
  failed there with `data/locations/0 must NOT have additional properties`. The
  tool reads which names the server takes from its schema (or, without one,
  from the locations it returns), so the labels stay as they are and the
  released versions keep working.

### Security

- **DNS provider credentials no longer reach the log.** A default set through
  the environment (`NPM_DEFAULT_LETSENCRYPT_DNS_CREDENTIALS`,
  `NPM_PROXY_LETSENCRYPT_DNS_CREDENTIALS`, ...) was printed in cleartext by the
  start-up line `field default from environment`, and the diff of the warning
  `managed resource was changed outside this tool` (and of a dry-run update)
  could carry the credential from the meta object. Both now show `***`, using
  the same list of secret names as `LOG_PAYLOADS`.
- `LOG_PAYLOADS` also masks the old password of a password change (`current`).
  Only the integration test harness changes a password, so this was never
  reachable from the tool itself.

## [1.1.1] - 2026-11-24

### Fixed

- **A certificate with a DNS challenge is requested again on the NPMplus
  development branch.** It dropped `npmplus_dns_challenge`: a non-empty
  `npmplus_dns_provider` is the DNS challenge now, and a request that still
  carried the switch was rejected. The switch is only sent to a server whose
  schema lists it.
- **Starting while NPM restarts no longer exits.** The login was retried, the
  flavour probe right after it was not - an NPM that went away in between ended
  the process. Both are now retried together, with a fresh login.

### Security

- OpenTelemetry 1.47.0, which the Docker client pulls in (GO-2026-6974), and
  `golang.org/x/net` 0.63.0.

## [1.1.0] - 2026-11-22

Forward authentication that cannot work no longer takes a host offline
silently. Coming from 1.0.x: see [MIGRATION.md](docs/MIGRATION.md#from-v10-to-v110)
if a container uses `auth_request`; otherwise nothing to do.

### Added

- **`auth_request_fallback`** (`closed`, `open`; `NPM_PROXY_AUTH_REQUEST_FALLBACK`)
  for proxy hosts and their locations. It decides what is written when
  `auth_request` names a provider NPMplus has no upstream for - neither an
  `auth_request_upstream` nor `AUTH_REQUEST_<PROVIDER>_UPSTREAM`: `closed`
  disables the whole host (an error in the log), `open` writes it without that
  forward authentication (a warning). A location inherits the host's value; one
  location with `closed` disables the whole host. Once the upstream exists, the
  next run writes the labels as they are again. **`open` serves the host
  without any login - never use it for an admin interface.**
- **The auth_request upstreams of NPMplus are read from its container**: the
  one named by `NPM_CONTAINER`, otherwise the one whose address, name, alias or
  compose service is the host of `NPM_URL`. Only the names of its
  `AUTH_REQUEST_*_UPSTREAM` variables are looked at - no value is kept, logged
  or shown. This needs `GET /containers/{id}/json` (`CONTAINERS=1` on a
  tecnativa socket proxy) and happens only when a label uses `auth_request`.
  `NPM_AUTH_REQUEST_PROVIDERS` names the providers instead, for NPMplus on
  another Docker host or an allowlist socket proxy. When they cannot be read,
  hosts are written as labelled, as before, and one warning says why.
- **Offline hosts.** A host NPMplus stored but nginx refused (`npmplus_nginx_online:
  false`, kept as `<id>.conf.err`) is logged with the nginx error after the write,
  listed in `/status` (`offline`, per resource `offline` and `nginx_error`) and
  counted in the new `npmsync_hosts_offline` metric. It is written once more -
  and again only after the auth_request upstreams or the NPMplus container
  changed, never in a loop. `/readyz` is not affected.
- `/status` reports the auth_request upstreams (`auth_request.state`, `source`,
  `reason`, `providers`) and the hosts a fallback applies to; `/metrics` counts
  them in `npmsync_auth_fallbacks{mode}`.

### Changed

- **A host whose forward authentication has no upstream is now disabled**
  (`auth_request_fallback: closed`, the default) instead of being written with
  a configuration nginx refuses and going offline silently. A host that does
  not exist yet is not created until the upstream exists: neither API can
  create a host disabled. Set `auth_request_fallback: open` - or
  `NPM_PROXY_AUTH_REQUEST_FALLBACK=open` - for hosts that may be served without
  the login in the meantime.
- A host that is about to be disabled is disabled before it is updated, so
  NPMplus never renders the configuration of a host that is going away.
- A run that cannot reach Docker or the NPM API is retried after 5 seconds,
  doubling up to a minute, instead of only at the next `RESYNC_INTERVAL`.
  Above all, this applies what an NPM restart changed as soon as its API
  answers again.

## [1.0.2] - 2026-11-19

### Fixed

- **Creating several hosts in one go no longer fails now and then with
  `EOF`.** NPM reloads nginx after every write, which closes the connection
  the tool keeps open for the next request. Updates and deletes were already
  replayed on a fresh connection; a create cannot be replayed safely, so it
  now always goes out on a connection of its own.

## [1.0.1] - 2026-11-16

### Fixed

- **Proxy hosts on the NPMplus development branch (the release after
  `2026-10-22-r1`) are written again.** It renamed `npmplus_crowdsec_appsec`
  and `npmplus_proxy_request_buffering` to `npmplus_disable_*`, turned the
  response buffering into a mode (`on_auto`, `off_auto`, ...), stores location
  modifiers without their trailing space and lets a location inherit its
  forward authentication (`global`). Every create and update of a proxy host
  failed there with `400 data must NOT have additional properties`. The tool
  reads which spelling the server expects from its schema, so the labels stay
  as they are and older releases keep working.

## [1.0.0] - 2026-11-01

The first stable release. Labels, environment variables, the ownership marker
and the `/status` and `/metrics` output now follow semantic versioning - see
[the 1.0 promise](docs/COMPATIBILITY.md#the-10-promise). Coming from a beta:
nothing to do, see [MIGRATION.md](docs/MIGRATION.md). The image is available
as `:1.0.0`, `:1.0`, `:1` and `:latest`.

### Changed

- **Deployment examples in [deploy/](deploy/README.md)** replace the compose
  files in the repository root: simple, standard and hardened stacks for NPM
  and NPMplus each, plus one for an NPM you already run. The hardened ones add
  an allowlist socket proxy, container isolation through a firewall and, for
  NPMplus, CrowdSec with its WAF. CI boots every stack and checks it end to end.
- **Streams: TLS and the PROXY protocol v1 together with UDP forwarding are a
  label error now**, as is a certificate request (`new`) for a stream. Both
  work over TCP only, and newer NPMplus releases refuse the combination. A
  certificate that only comes from a global default is not attached to such a
  stream.

### Fixed

- **Switches without effect in their combination are left out of the request.**
  Newer NPMplus releases refuse what they used to clear: request buffering
  switched off while CrowdSec AppSec runs, buffering for a `grpc`/`path`
  upstream, `fancyindex` for anything but `path`, `upstream_compression` for
  `path`, an auth service address without an auth service - for the host and
  each location. Such a host would have been rejected with `400` on every run;
  an explicit label is now named in a warning instead.
- The deployment examples' socket proxy (`tecnativa/docker-socket-proxy`
  0.3.0) did not start read-only; v0.5.0 does, on a current HAProxy.

## [1.0.0-beta.11] - 2026-10-24

Fixes found by running the integration suite against NPMplus `develop`, the
code of the next NPMplus release. No labels, variables or defaults changed;
nothing to do when upgrading from beta.10.

### Fixed

- **Hosts without a certificate did not converge on NPMplus `develop`.** It
  switches HTTP/3 off for them, like HTTP/2; the TLS cascade now does the same
  before comparing, so such a host is no longer rewritten on every run. HTTP/3
  needs TLS anyway.
- **Access lists read as "none" on NPMplus `develop`**, which returns them as an
  expanded `access_lists` relation instead of `npmplus_access_list_ids` - for the
  host and for its custom locations. Both are read now, and the flavour
  detection recognises NPMplus by any `npmplus_*` property.
- **Hosts with custom locations did not converge on NPMplus `develop`.** It
  keeps locations in a table of their own that fills an unset X-Frame-Options
  and auth service with `SAMEORIGIN` and `none`; those are adopted now, as for
  the host itself. The comparison also follows the rules the server applies to
  a host and each location (buffering only for http(s), fancyindex only for
  `path`, request buffering stays on while CrowdSec AppSec runs, …).
- **A sync could fail with `EOF`** when a write raced NPM closing an idle
  keep-alive connection. Updates and deletes are idempotent and are now
  replayed on a fresh connection, as reads already were.
- The integration suite uploads certificates without `domain_names` where the
  server reads them from the certificate itself.

## [1.0.0-beta.10] - 2026-10-23

Update this release **before** NPMplus: the next NPMplus release empties the
meta object of every host, and this is the release that keeps the owner of
your hosts somewhere that survives it. See
[docs/MIGRATION.md](docs/MIGRATION.md#from-v100-beta9-to-v100-beta10).

### Added

- **The ownership marker.** Every resource this tool writes now records its
  owner in a comment line at the top of its advanced configuration, as well as
  in the meta object wherever the server still has one:

  ```
  # npmplus-docker-sync: managed from Docker labels, do not edit or remove this line | v=1 key=app.example.com container=web index=0 ...
  ```

  NPMplus' development branch moves its meta object into columns
  (`meta_to_columns`), empties `meta` on every host while doing so and no
  longer accepts the property - and the meta object was the only place this
  tool knew its hosts by. Without the marker, the first NPMplus release
  carrying that migration would have turned every managed host into a
  hand-made one: never cleaned up again, and no longer told apart from the
  hosts of another sync instance. The advanced configuration survives the
  migration untouched, exists on all four kinds (except upstream NPM's streams,
  which keep the meta object), is stored verbatim, and a comment means nothing
  to nginx. Upstream NPM is marked the same way, so both servers behave alike.

  Hosts written by earlier releases are marked on the first run - one update
  per host, the hosts of stopped containers included, which are otherwise never
  written. A marker that names another host than the one carrying it (copied in
  the UI, or a first domain edited by hand) makes that host nobody's, so it is
  never deleted as an orphan.
- **What a server accepts is read from the server.** `GET /api/schema` serves
  the document both servers validate request bodies against; it now decides,
  field by field, what a payload carries - `meta`, the retired switches, the
  new NPMplus columns, `trust_forwarded_proto` on NPM 2.11 - including the type
  and the allowed values of a field. It is read at start-up, after a rejected
  payload and after the server reports a new version, also with a pinned
  `NPM_FLAVOUR`. Servers without it fall back to built-in knowledge, which the
  contract test checks against every vendored schema.
- **Support for NPMplus without the meta object**: the group is written to
  `npmplus_directory`, the DNS challenge of `certificate: new` to
  `npmplus_dns_*`, and the switches NPMplus retired (websockets and HTTP/2 are
  always on, caching and "block exploits" are gone, X-Forwarded-Proto is always
  trusted) are left out of the request and out of the comparison. A label that
  sets one of them explicitly gets a warning, once.
- An upgrade scenario in the integration suite: hosts are created, the server
  is replaced by a newer image on the same volume, and they must still be ours
  afterwards. Pull requests run NPM 2.11.3 → 2, the nightly run adds the
  current NPMplus → `develop`.

### Fixed

- **Redirections that keep the request's scheme were broken on NPMplus.** The
  default `scheme: auto` was written as `auto`, which NPMplus puts verbatim
  into `return 301 auto://...` since it switched back to nginx' `$scheme` in
  April 2026. It is written as `$scheme` for NPMplus now, and existing
  redirections are corrected on the first run. Upstream NPM keeps `auto`, which
  it translates itself.
- **`proxy_protocol: v2` was rejected by the current NPMplus release**, which
  declares the stream's proxy protocol as a boolean. The value is written in
  the type the server declares; where only "on" exists, v2 is stored as on and
  a warning says so.
- The contract test validated against NPMplus' development branch only, never
  against the release people run, and could not compile the current schemas at
  all: they use ECMAScript lookaheads, which Go's regular expressions lack. It
  now uses an ECMAScript engine and checks the NPMplus release 2026-10-22-r1,
  `develop`, NPM 2.16.0 and `master` - each with the dialect read from the
  schema and with the built-in fallback.
- **Release binaries are built with the newest Go patch release.** The CI and
  release workflows asked for Go "1.26" and got whatever the runner had
  cached - 1.26.9, which lacks the fix for GO-2026-6809 (crypto/x509 trusted
  compromised intermediate certificates). Every `setup-go` step now checks for
  the latest patch release.
- The integration suite uploaded certificates with a `meta` object, which the
  NPMplus development branch rejects; the Redth migration scenario is skipped
  on a server that has no meta object to carry Redth's marker.

### Changed

- The generated field reference names the columns NPMplus moved things to and
  says which switches it no longer offers.
- `docs/COMPATIBILITY.md` defines the ownership marker, not the meta keys
  alone, as the part of the 1.0 compatibility promise that records ownership.

## [1.0.0-beta.9] - 2026-09-27

### Added

- **`group`: proxy hosts, redirections, streams and 404 hosts sort themselves
  into the groups of the NPMplus UI.** NPMplus can fold its host lists into
  sections; until now that was the one thing a label could not do, so a
  label-driven setup ended up with the flat list it was trying to avoid.
  `npm.proxy.group: "Production"` puts a resource into a group (aliases
  `directory`, `folder`, `category`, `ui.group`), `NPM_DEFAULT_GROUP` and
  `NPM_<KIND>_GROUP` do it for every container at once, and the label works on
  all four resource kinds because NPMplus groups all four of its lists.

  The label has three states rather than two. No label leaves the resource in
  whatever group it already has - including one picked by hand in the UI, which
  is adopted so it does not read as a drift and get rewritten on every Docker
  event. A name moves the resource there and keeps it there. `none` (or `off`)
  is the spelling that takes a resource out of its group, and the way a single
  container opts out of an `NPM_DEFAULT_GROUP`.

  The group lives in `meta.directory`, the object this tool already writes its
  ownership markers into, so it needs no newer NPMplus than any other label. It
  is part of the fingerprint, so a changed group is written to an existing
  resource. Upstream nginx-proxy-manager has no grouping in its UI, so `group`
  is treated as NPMplus-only: left out of the request and reported once, like
  `ssl.http3`. A name longer than 255 characters is refused with the label
  named, because NPMplus would truncate it.

### Changed

- **The generated field reference documents what each label does.** The one
  line description of every field was in the table all along but never
  rendered; [docs/FIELDS.md](docs/FIELDS.md) now has a "What it does" column
  for all four resource kinds and for custom locations, spells enum values out
  instead of printing "enum", and carries the NPMplus marker next to the label
  rather than in the last column. The location fields that used to say only
  "inherited from the host" say what they actually switch.

## [1.0.0-beta.8] - 2026-09-17

### Fixed

- **A flaky readiness check in the integration suite.** `/readyz` was probed
  exactly once, right after the host had appeared in NPM - but readiness flips
  when the worker records the result of its run, on another goroutine, so a
  single shot could legitimately still see "no reconciliation yet" and failed
  the daemon scenario. It is polled for up to 30 seconds now, and the response
  body is carried into the failure message, because the three `503` reasons
  need very different fixes. Test-only: the shipped binary is unchanged from
  v1.0.0-beta.7.

## [1.0.0-beta.7] - 2026-09-17

**Payloads are written for the server's release, not just for its flavour.**
Upstream NPM 2.11 - the oldest version this project claims to support - could
not be written to at all.

### Fixed

- **Upstream NPM 2.11 rejected every proxy host and every stream.** Its request
  schemas set `additionalProperties: false`, and two fields this tool always
  sent only exist from 2.12 on: `trust_forwarded_proto` on proxy hosts and
  `certificate_id` on streams. 2.11 answered `data should NOT have additional
  properties` and the whole write failed. The payload builders now take a
  `Dialect` - the flavour *plus* the version reported by `GET /api/`, read
  before the first write - and leave those fields out on an older server. Left
  out, not sent as `false`: on an update an omitted field keeps its stored
  value, so `false` would silently turn the setting off. A server that reports
  no comparable version - NPMplus reports a string - counts as new enough, so
  an unknown server still gets the full payload and, at worst, its own error
  message naming the field.
- **Booleans returned as integers failed to decode.** NPM up to 2.11 serialises
  the switches as the SQLite integers they are stored as (`"ssl_forced": 1`),
  while 2.12 and NPMplus return real booleans. Every boolean in the response
  models is read through `Flag` now, which accepts both shapes and always
  writes a boolean back.
- **A host without a certificate was updated on every run.** `http2_support` is
  part of the cascade the server applies before storing a host, and the two
  upstream releases disagree about that half of it although they ship the same
  `cleanSslHstsData`: 2.11 stores `0` for a certificate-less host, 2.12 stores
  what it was sent. The rule is applied here now, so the fingerprint matches
  what the API actually stored under either release instead of producing
  another pointless update on every Docker event and every resync. HTTP/2 needs
  TLS, so a host without a certificate loses nothing by it.

## [1.0.0-beta.6] - 2026-09-17

### Fixed

- **Current NPMplus was detected as upstream NPM.** The detection took any
  `version` in `GET /api/` as the upstream marker, but NPMplus reports one too:
  as a string (`"2026-07-24-r1-a30a954-2.15.1"`) where upstream NPM reports an
  object (`{major, minor, revision}`). Only the shape tells the two apart,
  so the shape decides now; an absent or `null` version stays inconclusive and
  lands on the NPMplus default as before. A misdetected server was sent the
  wrong payload dialect for every single write.
- **Every stream listing against NPMplus 2.15.1 failed to decode.**
  `npmplus_proxy_protocol_forwarding` used to be an integer enum (`0`, `1`, `2`
  for off, v1, v2) and is declared a boolean in 2.15.1 - which still coerces
  `0` and `1` on the way in, rejects `2` with "must be boolean", and reports
  the stored value back as `true`/`false`. The new `ProxyProtocolLevel` decodes
  numbers, booleans and their string spellings; writing stays numeric, because
  that is what both generations take.

### Changed

- **The integration stack comes up for both images** (test-only). NPMplus
  registers an ACME account on its first boot and stays down when that fails,
  so the stack now registers without an address against the Let's Encrypt
  *staging* directory instead of sending `admin@example.com` to production -
  which production rejects, and which a throwaway stack has no business
  creating accounts in anyway. And jc21 refuses to start *without*
  `/etc/letsencrypt` while NPMplus refuses to start *with* it - its `start.sh`
  reads that mountpoint as a pending certbot migration - so the mount target is
  derived from the image name and can be overridden with
  `NPM_LETSENCRYPT_TARGET`.
- **The harness speaks the NPMplus session** (test-only): it keeps a cookie
  jar, because NPMplus sets an httpOnly cookie instead of returning the JWT,
  and it no longer accepts a redirect as "the API answers here" - NPMplus sends
  a `301` to https on the admin port, and following it lands on a self-signed
  certificate only the insecure client tolerates. The certificate scenario also
  cleans up in the right order now: a certificate deleted while a host still
  references it makes NPMplus refuse to reload nginx at all, which failed every
  later scenario with a `500`.

## [1.0.0-beta.5] - 2026-09-17

> **About the `v1.0.0-beta.4` tag.** It was placed on the beta.3 commit, so the
> release and the image published under it contain beta.3. Everything listed
> under [1.0.0-beta.4](#100-beta4---2026-09-16) below first shipped in
> `v1.0.0-beta.5`.

### Fixed

- **The integration stack could not start.** Both server images refuse to boot
  without their data directories - upstream NPM wants `/data` *and*
  `/etc/letsencrypt`, NPMplus wants `/data` - so every job of the new
  integration matrix failed before the first test. The compose stack now mounts
  named volumes for both. The NPM container also lost its healthcheck: it
  assumed a shell, `wget` and a plain-http admin API, none of which holds for
  both images. The harness probes the API itself instead, under http *and*
  https, because NPMplus serves its admin API with a self-signed certificate.
- **The sync instance id fell back to the host name.** Inside a container that
  is the short container id, so it changed with every recreate - and an
  instance whose identity changes considers its own resources to belong to
  somebody else, which would leave them un-managed (never updated, never
  deleted). When the Docker daemon id is not readable there is now no instance
  id at all, which means "every resource with our marker is ours": the right
  answer for a single instance, and the documented reason to set
  `SYNC_INSTANCE_ID` explicitly when several share one NPM. The bundled
  `docker-compose.yml` now allows `INFO` on the socket proxy so the daemon id
  is available in the first place.

## [1.0.0-beta.4] - 2026-09-16

**Deletion is now hard to trigger by accident.** Five situations in which this
tool could remove a production host are fixed, and a guard stops the ones
nobody thought of yet. See [docs/DELETION.md](docs/DELETION.md).

### Fixed

- **A typo in a label no longer deletes the host.** A container whose labels
  could not be parsed produced no resources, so its hosts looked orphaned and
  were deleted - `npm.proxy.port: "80a"` was enough to take a host down. Such a
  container is now recorded as *protected*: every resource whose meta names it
  survives the run, and the offending label is logged.
- **A stopped or crash-looping container no longer deletes its host.** Only
  running containers were listed, so `docker stop`, a failed update or a crash
  loop removed the host - and the restart created a new one with a new id.
  Containers are now listed regardless of state and `NPM_ON_STOP` decides:
  `disable` (the default), `keep` or `delete`. `NPM_STOP_GRACE` (default `1m`)
  swallows restarts and recreates entirely. A stopped container's resource is
  never reconfigured, only enabled or disabled, so its identity survives.
- **Several sync instances no longer delete each other's hosts.** Ownership was
  decided by the `managed_by` marker alone, so two Docker hosts driving one NPM
  each saw the other's resources as orphans. Every resource now carries a
  `managed_instance` stamp (`SYNC_INSTANCE_ID`, defaulting to the Docker daemon
  id); resources of another instance are never updated and never deleted.
  Resources written by earlier releases carry no stamp and are adopted once.
- **A mass deletion is refused.** `DELETE_GUARD` (default `0.5`) caps the share
  of the managed resources one run may delete; a run that would delete all of
  them, that saw no containers at all, or that finds resources created with a
  different `LABEL_PREFIX` is stopped and reported with the reason. That covers
  the accidents a reconciler cannot tell from an intention: a changed prefix,
  `NPM_EXPOSED_BY_DEFAULT=false`, a socket proxy answering with an empty list.
  `DELETE_GUARD_MIN` (default 3) keeps small setups usable, `DELETE_GUARD=off`
  disables the guard.
- **A broken Docker event stream is visible.** The listener reconnects
  silently, so a disconnected stream left `/readyz` green while the tool only
  reacted on the periodic resync. The stream state is now part of
  `worker.Status()`, reported by `/readyz` (`503` after two minutes down) and
  by `/status` and `/metrics`.
- **`ssl.http3` no longer warns on every host against upstream NPM.** Its
  default is `true`, so every proxy, redirect and 404 host reported an NPMplus
  field the user never asked for. Only fields a *label* set are reported now,
  and the NPMplus fields are stripped from the resource before it is compared,
  which also removes a permanent "update on every run" for that flavour.
- **`npm.proxy.location_config` was parsed as a malformed location block.**
  After separator normalisation it looks like `location.config`; the field
  table is now consulted first.
- **`ProxyHost.npmplusOnly()` was incomplete** (`access_list_type`,
  `auth_request_upstream`). A test now walks every `Plus` field of the table
  and checks that it is both reported and stripped.
- **Label normalisation was not idempotent** for names with stray spaces, and
  a domain like `".."` produced a resource without an identity. Both were found
  by the new fuzz targets.

### Added

- **`/status` and `/metrics`.** `/status` is a JSON document listing every
  managed resource with its container, id, certificate, enabled state, last
  error and backoff; `/metrics` is a Prometheus exposition with runs, errors,
  created/updated/deleted/failed/skipped counters, blocked deletions, managed
  resources per kind, certificate matches per class and the event stream state.
- **`validate` and `sync` subcommands.** `validate` parses the labels of the
  running containers - or of a rendered compose configuration
  (`docker compose config --format json`), in which case it needs neither
  Docker nor NPM - reports what they would produce and exits non-zero on a
  broken set. `sync` performs exactly one reconcile and exits with a status
  code, which is what a pipeline or a test harness wants.
- **A field diff in dry-run and drift reports.** `would update` now names the
  fields (`forward_port: 80 → 8080`), and a managed resource that was changed
  in the NPM UI is logged with the diff before it is overwritten.
- **Flavour re-detection at runtime.** A `400 ... additional properties` from a
  server whose dialect was auto-detected triggers a re-probe, and the periodic
  resync notices a changed server version - so upgrading NPM or NPMplus under a
  running process is picked up instead of failing forever.
- **An integration suite** (`make integration`) that runs the real binary
  against real NPM and NPMplus containers: every resource kind created, updated
  and deleted with an HTTP check through nginx, stop/start/restart/rename,
  adoption, the Redth migration, the typo and prefix safeguards, two instances,
  `DRY_RUN`, an NPM restart mid-run, the socket proxy, `NPM_SECRET_FILE`,
  certificates (upload, wildcard vs exact, poll) and access lists by name. It
  runs in CI against the minimum supported NPM, the current NPM and NPMplus on
  every pull request, and against the moving tags nightly.
- **Fuzz targets** for the label grammar (`make fuzz`) and a convergence
  property test that reconciles twice - and once more from a cold cache -
  against a fake that stores what the *payload* would have written.
- **Version-pinned schema vendoring.** `internal/npm/testdata/schema/<flavour>/<ref>/`
  holds one directory per supported release, configured in
  `scripts/schema-refs.json`; the contract test validates every payload against
  each of them, and the weekly drift job additionally checks the latest
  releases.
- **Documentation:** [DELETION.md](docs/DELETION.md) (when something is
  deleted, and what stops it), [COMPATIBILITY.md](docs/COMPATIBILITY.md)
  (supported versions and the 1.0 compatibility promise), a generated
  NPMplus-only field table, the socket proxy permissions in
  [SECURITY.md](SECURITY.md), and an upgrade guide in
  [MIGRATION.md](docs/MIGRATION.md).

### Changed

- `RESOLVE_CONTAINER_IP` gained the per-resource label back (`resolve_ip`),
  which beta.3 had dropped from the field table.
- Coverage is measured with `-coverpkg=./...` and a minimum of 75% is enforced
  in CI.

## [1.0.0-beta.3] - 2026-09-16

**Labels from [Redth/npm-docker-sync](https://github.com/Redth/npm-docker-sync)
work unchanged, certificates pick themselves, and one label is enough for a
complete host.** See [docs/MIGRATION.md](docs/MIGRATION.md).

### Breaking

- **`host` is the upstream, not the domain.** The domain is `domains` (alias
  `domain`), and `host` is the target to forward to - the meaning it has in
  Redth's labels. A proxy host or stream whose `host` looks like a domain and
  that has no `domains` is rejected with a message naming both labels, instead
  of quietly creating a host for the wrong name. Redirection and 404 hosts have
  no upstream, so `host` remains an alias for `domains` there.
- **`npm.enable` is no longer required.** Every container carrying at least one
  label of the namespace is managed; `npm.enable=false` opts out.
  `NPM_EXPOSED_BY_DEFAULT=false` restores the old opt-in behaviour.
- **New defaults.** `certificate` and `ssl.forced` default to `auto`,
  `ssl.http2` and `ssl.http3` to `true`, `forward_port` to `auto`, and the
  NPMplus switches `crowdsec_appsec`, `request_buffering` and
  `response_buffering` to active. Existing hosts are updated accordingly on the
  first run - use `DRY_RUN=true` first, and pin the old values with
  `NPM_DEFAULT_*` / `NPM_<KIND>_*` if you prefer them.
- **Hosts created by Redth are no longer adopted automatically.** Its marker
  (`managed_by: npm-docker-sync`) used to be recognised as a legacy marker of
  this tool, which would have let two running tools delete each other's hosts.
  Migration is now explicit: `MIGRATE_FROM_REDTH=true`.

### Added

- **Redth label compatibility.** Both index positions
  (`npm.proxy.1.domains` and `npm.1.proxy.domains`), both namespace separators
  (`npm.` and `npm-`), the shorthand `npm.domains`, and `.`/`_`/`-` as
  interchangeable separators inside a field name. Every entry of Redth's label
  table has a unit test.
- **Redth environment compatibility.** `NPM_EMAIL`, `NPM_PASSWORD`,
  `NPM_CONTAINER_NAME` (its networks are used for upstream resolution) and the
  `NPM_PROXY_*` defaults. Each alias that is used is logged once with the
  canonical name it maps to.
- **Automatic certificate selection.** `certificate` accepts `auto` (the
  default), an id, a domain, `name:<nice name>`, `new` or `none`. `auto` ranks
  the certificates NPM holds - exact, exact+SANs, mixed, wildcard - breaking
  ties by remaining validity and id, skipping expired entries, deleted ones and
  NPMplus client CAs (`provider: mtls`). Wildcards cover exactly one label
  (RFC 6125) and internationalised domains are compared as punycode. A
  certificate that already fits is kept unless a candidate matches in a better
  class, and the list is polled every `CERTIFICATE_POLL_INTERVAL` (default
  `1m`) so a certificate created in the UI reaches its hosts without a restart.
  `NPM_CERTIFICATE_PARTIAL` decides what happens when no certificate covers
  every domain, `NPM_CERTIFICATE_AUTO_CREATE` requests one when nothing
  matches.
- **Global defaults for every field.** `NPM_<KIND>_<FIELD>` and
  `NPM_DEFAULT_<FIELD>` set the default of any label field, including every
  alias, so `NPM_PROXY_SSL_FORCE` and `NPM_PROXY_HSTS_SUBDOMAINS` work as they
  do in Redth. Labels win over the environment, values are validated at
  start-up, the effective defaults are logged, and a variable in that namespace
  that names no field is reported instead of ignored.
- **Upstream port detection.** `forward_port` defaults to `auto`: a single
  exposed TCP port is used as-is, several are decided by
  `NPM_PORT_PREFERENCE` (default `80,8080,3000,8000,443`), and a container that
  offers no usable port is skipped with a message naming what it found.
- **The NPMplus feature set as labels.** `ssl.http3`, `noindex`,
  `crowdsec_appsec`, `request_buffering`, `response_buffering`,
  `upstream_compression`, `fancyindex`, `x_frame_options`, `auth_request`,
  `auth_request_upstream`, `location_config`, and for streams
  `proxy_protocol`, `proxy_tls`, `advanced_config` and `description` (which
  defaults to the container name). The three inverted API switches are written
  positively as labels and negated on the way in; the explicit `disable_*`
  spellings are accepted too.
- **Custom locations gained the NPMplus fields**, including the location type
  (`prefix`, `exact`, `regex`, `iregex`, `prefer`, `named`) and per-location
  switches, all inherited from the host unless overridden.
- **Access lists by name.** `access_list: Intern,VPN` is resolved against
  `/api/nginx/access-lists`. An unknown name skips the resource - a typo must
  never turn a protected host into a public one.
- **Unknown labels are reported** with a suggestion
  (`did you mean npm.proxy.ssl.forced?`). `STRICT_LABELS=true` skips the
  resource instead of only warning.
- **Domain conflicts are detected before the write.** A domain a foreign host
  already serves is reported with that host's id and owner instead of
  producing NPM's `domain already in use`.
- **Per-resource backoff.** A resource the API rejects is retried with a
  growing delay (30 s up to 30 min) instead of on every event; a change to its
  labels clears the backoff.
- **`<NAME>_FILE` for every variable**, not just the password.
- **A generated field reference**, [docs/FIELDS.md](docs/FIELDS.md), produced
  from the same table the parser uses and verified in CI, plus
  [docs/MIGRATION.md](docs/MIGRATION.md).

### Changed

- **NPMplus-only settings no longer fail against upstream NPM.** They are left
  out of the request and reported once per resource, so the new defaults
  (HTTP/3 among them) do not break that flavour. Configurations upstream NPM
  genuinely cannot express still fail with a message naming the feature.
- **`letsencrypt.email` / `.agree` are only required for upstream NPM.**
  NPMplus takes the ACME account from its own `ACME_EMAIL`, so `certificate:
  new` works there without them.
- **A start-up overview** reports how many containers are managed, opted out
  or unlabelled.

## [1.0.0-beta.2] - 2026-09-16

**Writing to NPMplus works again.** Every create and update failed in
`v1.0.0-beta.1` with `400 data must NOT have additional properties`, for all
four resource types, because the response model was marshalled straight back as
the request body.

### Fixed

- **Create and update no longer send fields the API rejects.** Both NPM and
  NPMplus validate every write against a JSON schema with
  `additionalProperties: false`. The old client sent its response struct as the
  request body, which carried read-only fields (`id`, `created_on`, ...), the
  write-protected `enabled` flag and, on NPMplus, the removed
  `access_list_id` - so nothing could ever be written. Request payloads are now
  separate types, one per resource kind and API flavour
  (`Resource.Payload(Flavour)`), each mirroring exactly one request schema.
- **`enabled` is actually applied.** Neither API accepts the property in a
  write body; both expose `POST <collection>/{id}/enable` and `/disable`
  instead. The worker now compares the desired state against the live one and
  calls those endpoints, for all four kinds. Previously `npm.<kind>.enabled=false`
  was silently ignored while still being part of the fingerprint, which - once
  writing worked - would have produced an endless update loop.
- **Custom locations satisfy the NPMplus schema.** `npmplus_access_list_ids`
  and `npmplus_access_list_type` are mandatory on every location block there;
  without them the first host using `location.<n>.*` labels was rejected. The
  type defaults to `global` (inherit the proxy host's access list).
- **TLS settings are normalised like the server does.** NPMplus clears
  `ssl_forced` without a certificate, `hsts_enabled` without `ssl_forced` and
  `hsts_subdomains` without HSTS (`internalHost.cleanSslHstsData`). The
  fingerprint was taken over the raw label values, so a half-configured host
  could never match what the server stored: the in-memory cache papered over it
  within a process lifetime, but every restart rewrote each affected resource
  once, forever. The same cascade is now applied before hashing. The same goes
  for access lists, where NPMplus drops the ids of any location that is not
  `custom`.
- **Upstream IPs no longer come from an unreachable network.** With
  `NPM_NETWORK` set, the address is taken from that network only; a container
  that is not attached to it is skipped with a warning naming the networks it
  *is* on, instead of falling through to an alphabetically chosen address NPM
  cannot route to. `NPM_NETWORK_STRICT=false` restores the old behaviour. The
  preferred-network list is also de-duplicated (it used to log
  `npm-frontend,npm-frontend,socket-proxy`).
- **A single rejected resource no longer makes the process unready.**
  `/readyz` now answers `503` only before the first run and while Docker or the
  NPM API is unreachable; resources the API refused are reported as a counter
  in the body (`ok: 12 managed hosts, 1 failed, ...`). A broken label set on one
  container used to flip the container to `unhealthy`.
- **Dry-run updates are reported on every run.** The dry-run path primed the
  state cache with a write that never happened, so `would update` appeared once
  and then vanished. It now leaves the cache alone, like the create path
  already did.
- **This container's own Docker events are ignored**, and `health_status` is no
  longer subscribed to at all. A container's health does not change its labels
  or its IP, and this container's own health flapping triggered a reconcile
  every time.
- `defer resp.Body.Close()` inside the retry loop of `Client.do` is gone; each
  attempt closes its own body. The login path no longer closed the body twice.
- `APIError.Path` is populated (the path used to be folded into `Method`).

### Added

- **API flavour detection.** NPM and NPMplus have incompatible request schemas,
  so the dialect is probed once after login - from an existing proxy host's
  field names, falling back to the `version` object of `GET /api/` - and
  logged. Pin it with `NPM_FLAVOUR=npmplus|npm` (alias `NPM_FLAVOR`) if the
  probe guesses wrong. A configuration the flavour cannot express (HTTP/3 on
  upstream NPM, several access lists on upstream NPM, `certificate_id=new` on
  an NPMplus stream) is refused locally with a message naming the feature,
  rather than as an opaque 400.
- **Diagnostics for schema rejections.** At `LOG_LEVEL=debug` every request is
  logged with its top-level field names, and a rejected one additionally with
  the status and the API's message - exactly what an
  `additionalProperties: false` error withholds. `LOG_PAYLOADS=true` (alias
  `NPM_DEBUG_PAYLOADS`) adds the full body; values of credential-looking keys
  are redacted, because the `meta` object can carry DNS provider tokens.
- `access_list_ids` / `access_list_type` labels for proxy hosts and custom
  locations, mapping to NPMplus' `npmplus_access_list_ids` /
  `npmplus_access_list_type` or NPM's single `access_list_id`. The old
  `access_list_id` label keeps working as the single-id shorthand.
- `ssl.http3` (NPMplus' `npmplus_http3_support`) and `trust_forwarded_proto`
  labels.
- `NPM_NETWORK_STRICT` (default `true`).

### Changed

- Stream ports are modelled as `npm.Port`, which decodes both the integer form
  (NPM) and the string form (NPMplus, including `"8080-8090"` ranges and
  `"$server_port"`), and encodes whichever the target flavour requires.
- `Worker.Status()` returns a `Status` struct separating infrastructure
  failures from per-resource ones.
- Log wording: a partially applied run is now `reconciliation finished with
  errors` with the result counters attached, instead of
  `reconciliation failed`, which suggested nothing had happened.

### Tests

- `internal/npm/contract_test.go` marshals a fully populated payload for every
  resource kind and validates it against the **real** NPM and NPMplus request
  schemas (16 combinations), vendored into `internal/npm/testdata/schema` by
  `scripts/vendor-schemas.py` (`make schemas`). Re-adding `enabled` to a
  payload fails the build with the same complaint the server made. A weekly
  `schema-drift` workflow re-vendors the schemas and re-runs the test, so an
  upstream schema change surfaces before a user hits it.
- Coverage for the enable/disable reconciliation (including that it converges
  and never issues a `PUT`), the TLS cascade, dry-run cache behaviour, the
  strict network selection, access list labels, flavour detection and the
  fatal/partial error split.

### Upgrading from v1.0.0-beta.1

No configuration change is required. Two behaviours differ in practice:

- With `NPM_NETWORK` set, containers outside that network are now skipped
  instead of getting an unreachable upstream. The warning names the networks
  they are on; attach them, set `forward_host`, or set
  `NPM_NETWORK_STRICT=false`.
- `npm.<kind>.enabled=false` now takes effect. Hosts you had labelled that way
  and that are currently enabled in NPM will be disabled on the next reconcile.

> [!CAUTION]
> Before enabling `DELETE_ORPHANS`, make sure every container whose hosts
> should survive still carries `npm.enable=true` - **including the NPM/NPMplus
> container itself**. A resource this tool created keeps its ownership marker
> for good, so once its labels are gone it is an orphan. `DRY_RUN=true` lists
> what would be removed.

## [1.0.0-beta.1] - 2026-09-16

### Added

- `npmplus-docker-sync healthcheck` subcommand that probes `HEALTH_ADDR/readyz`;
  the container image now ships a `HEALTHCHECK` using it, and both compose
  files define a matching `healthcheck:` block.

### Changed

- The shutdown flush no longer deletes orphaned resources. When a whole
  compose stack goes down, the labelled containers usually stop before this
  one; a final reconcile with deletion enabled wiped every managed resource.
  Creates and updates still happen on shutdown, deletion resumes on the next
  start (or the next periodic resync).
- The builder stage is pinned to `$BUILDPLATFORM` and cross-compiles; arm64
  and armv7 images are no longer built under QEMU emulation.
- CI builds the same platform set as the release (`linux/arm/v7` added) and
  smoke-tests the amd64 image.

### Fixed

- Release workflow: syft is installed before GoReleaser runs (`sboms:` needs
  it), `latest` is applied explicitly via `flavor: latest=auto`, and the
  duplicate buildx provenance attestation is disabled.
- CI: `golangci-lint-action` bumped to v7 to match the v2 config schema.
- `.gitignore`/`.dockerignore` ignore the current binary name.
- CI: `golangci-lint` pinned to `v2.13.2` (was `v2.1`). golangci-lint
  type-checks with its own compiled-in `go/types`, so a release built with an
  older toolchain than `GO_VERSION` fails every package with "export data
  version 4 is greater than maximum supported version 2". `v2.1` is built with
  go1.24 and cannot lint Go 1.26 sources.
- All GitHub Actions bumped to their current majors (`checkout@v7`,
  `setup-go@v7`, `upload-artifact@v7`, `docker/*@v4`/`v6`/`v7`,
  `goreleaser-action@v7`, `attest-build-provenance@v4`, `codeql-action@v4`,
  `stale@v11`, `golangci-lint-action@v9`). The previous pins were node20-era
  actions.
- CI: the `govulncheck` job runs through `scripts/govulncheck.sh`, which fails
  on any reachable vulnerability that is not listed with a justification in
  `.govulncheck-allow`, and warns about entries there that are no longer
  reported. A bare `govulncheck ./...` can never pass: GO-2026-4883 and
  GO-2026-4887 are daemon-side Moby bugs whose fix only exists in
  `github.com/moby/moby/v2`, so every Docker *client* symbol this project calls
  is reported as reachable. Both are listed as accepted.

### Tests

- `TestWorkerRunFlushDoesNotDeleteOrphans` guards the shutdown-flush change:
  a managed resource whose container is already gone must survive `Run` with a
  cancelled context. The fake NPM API now honours context cancellation, so the
  initial reconcile cannot delete before the flush.
- `TestHealthcheck` covers the new subcommand (unset address, 200, 503,
  malformed address, wildcard-to-loopback rewrite, connection refused). The
  `main` package previously had no tests at all.

## Before the rename

The two entries below come from `npm-docker-sync`, this project's name before
it became `npmplus-docker-sync`. Their version numbers were never tagged in
this repository and have nothing to do with the 1.x series above.

### npm-docker-sync 2.0.0 - 2026-09-16

The project was renamed from `npm-docker-sync` to **`npmplus-docker-sync`** and
now targets full feature parity with
[Redth/npm-docker-sync](https://github.com/Redth/npm-docker-sync), plus NPMplus
compatibility.

#### Added

- **All four NPM resource types**: proxy hosts (`npm.<i>.proxy.*`),
  redirection hosts (`npm.<i>.redirect.*`), TCP/UDP streams
  (`npm.<i>.stream.*`) and 404 hosts (`npm.<i>.404.*` / `.dead.*`), each with
  their own API endpoint, cache bucket and fingerprint.
- **Indexed labels**: a single container can define many resources
  (`npm.0.proxy.host`, `npm.1.redirect.host`, `npm.2.stream.incoming_port`).
  Labels without an index belong to index `0`; `npm.<i>.enable=false` switches
  one index off.
- **IP-based upstream resolution**: the upstream defaults to the container's
  IPv4 address (preferring `NPM_NETWORK`, then a network shared with this
  container), which removes the most common cause of `502 Bad Gateway`.
  Disable with `RESOLVE_CONTAINER_IP=false` or `<kind>.resolve_ip=false`.
- **Custom location blocks** for proxy hosts
  (`npm.proxy.location.<n>.path`, `.forward_host`, `.forward_port`,
  `.forward_scheme`, `.advanced_config`).
- `SYNC_KINDS` to limit which collections are managed.
- `npm.Resource` interface so one reconcile implementation serves every kind.

#### Changed

- Module path is now `github.com/VentumPhoenix/npmplus-docker-sync`; the image
  is published as `ghcr.io/ventumphoenix/npmplus-docker-sync`.
- The ownership marker changed to `managed_by: npmplus-docker-sync` and now
  also records the label index (`managed_index`).
- The state cache tracks fingerprints per resource kind, so the same domain can
  be a proxy host and a 404 host without colliding.
- A collection that answers `404` (not supported by a fork) is skipped with a
  warning instead of failing the run.

#### Migration from 1.x

Resources created by 1.x carry the old `managed_by: npm-docker-sync` marker,
which is still recognised: they are adopted, re-stamped with the new marker,
and cleaned up like any other managed resource when their container is gone.
Hand-made entries remain untouched. Run once with `DRY_RUN=true` to preview
the updates.

Upstreams also change from container names to container IPs in 2.0. Set
`RESOLVE_CONTAINER_IP=false` to keep the previous behaviour.

### npm-docker-sync 1.0.0 - 2026-09-15

#### Added

- Label-driven synchronisation of Docker containers to Nginx Proxy Manager
  proxy hosts (`npm.enable`, `npm.proxy.host`, `npm.proxy.port`, …).
- Dual authentication: automatic detection of NPM's JWT bearer tokens and
  NPMplus' httpOnly session cookies, with proactive refresh and retry on 401.
- Initial reconciliation on startup and a periodic full resync
  (`RESYNC_INTERVAL`).
- Event debouncer (`DEBOUNCE_INTERVAL`, `DEBOUNCE_MAX_WAIT`) that collapses
  bursts such as `docker compose up` into a single reconcile.
- Single-worker queue so all NPM API writes stay sequential (no SQLite lock
  contention).
- Thread-safe fingerprint cache (`sync.RWMutex`) for idempotent reconciles.
- Ownership marker (`managed_by: npmplus-docker-sync`) so only self-created proxy
  hosts are ever deleted; `ADOPT_EXISTING` and `DELETE_ORPHANS` control the
  edge cases.
- Docker endpoint support for unix sockets and TCP (docker-socket-proxy), with
  server-side event filters.
- Graceful shutdown on SIGINT/SIGTERM including a final flush with a detached
  context.
- Let's Encrypt support via `certificate_id=new`, including adoption of the
  certificate id NPM assigns afterwards.
- Optional health endpoint (`HEALTH_ADDR`) exposing `/healthz` and `/readyz`.
- `DRY_RUN` mode, structured logging (`log/slog`, text or JSON) with redacted
  credentials.
- Multi-stage `scratch` image running as `1000:1000`, published for
  linux/amd64, arm64 and arm/v7.

[Unreleased]: https://github.com/VentumPhoenix/npmplus-docker-sync/compare/v1.2.0...HEAD
[1.2.0]: https://github.com/VentumPhoenix/npmplus-docker-sync/compare/v1.1.2...v1.2.0
[1.1.2]: https://github.com/VentumPhoenix/npmplus-docker-sync/compare/v1.1.1...v1.1.2
[1.1.1]: https://github.com/VentumPhoenix/npmplus-docker-sync/compare/v1.1.0...v1.1.1
[1.1.0]: https://github.com/VentumPhoenix/npmplus-docker-sync/compare/v1.0.2...v1.1.0
[1.0.2]: https://github.com/VentumPhoenix/npmplus-docker-sync/compare/v1.0.1...v1.0.2
[1.0.1]: https://github.com/VentumPhoenix/npmplus-docker-sync/compare/v1.0.0...v1.0.1
[1.0.0]: https://github.com/VentumPhoenix/npmplus-docker-sync/compare/v1.0.0-beta.11...v1.0.0
[1.0.0-beta.11]: https://github.com/VentumPhoenix/npmplus-docker-sync/compare/v1.0.0-beta.10...v1.0.0-beta.11
[1.0.0-beta.10]: https://github.com/VentumPhoenix/npmplus-docker-sync/compare/v1.0.0-beta.9...v1.0.0-beta.10
[1.0.0-beta.9]: https://github.com/VentumPhoenix/npmplus-docker-sync/compare/v1.0.0-beta.8...v1.0.0-beta.9
[1.0.0-beta.8]: https://github.com/VentumPhoenix/npmplus-docker-sync/compare/v1.0.0-beta.7...v1.0.0-beta.8
[1.0.0-beta.7]: https://github.com/VentumPhoenix/npmplus-docker-sync/compare/v1.0.0-beta.6...v1.0.0-beta.7
[1.0.0-beta.6]: https://github.com/VentumPhoenix/npmplus-docker-sync/compare/v1.0.0-beta.5...v1.0.0-beta.6
[1.0.0-beta.5]: https://github.com/VentumPhoenix/npmplus-docker-sync/compare/v1.0.0-beta.4...v1.0.0-beta.5
[1.0.0-beta.4]: https://github.com/VentumPhoenix/npmplus-docker-sync/compare/v1.0.0-beta.3...v1.0.0-beta.4
[1.0.0-beta.3]: https://github.com/VentumPhoenix/npmplus-docker-sync/compare/v1.0.0-beta.2...v1.0.0-beta.3
[1.0.0-beta.2]: https://github.com/VentumPhoenix/npmplus-docker-sync/compare/v1.0.0-beta.1...v1.0.0-beta.2
[1.0.0-beta.1]: https://github.com/VentumPhoenix/npmplus-docker-sync/releases/tag/v1.0.0-beta.1
