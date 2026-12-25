# Organization compliance and SSO operations

## Data subject requests (CF-127)

`tenant.settings.write` grants access to `/v1/tenant/compliance/*`; requests require
`X-Organization`. Verify the requester's identity through your support process
before requesting erasure. POST `contacts/{uuid}/requests` with `kind: export` or
`erase`; poll `requests/{uuid}`. A durable request row survives Redis outages;
Asynq retries and a daily 02:00 UTC sweep recover unfinished work. Exports use
ioengine's streaming ZIP writer and private storage; attachments use UUID entry
names, never user filenames. Message JSON is paged into `messages/{uuid}.json`.
The archive includes contact, conversations, messages, linked AI runs, consents
and attachment bytes/manifest. The API download link is permission checked,
expires after seven days, and the daily sweep purges expired objects/versions.
ZIP uncompressed content is capped at 1 GiB; larger subjects require a separately
reviewed export job. Temp archives have private permissions and are removed.

Erasure purges attachment originals/thumbnails and their retained S3 versions,
old subject exports, message bodies/attributes, conversation free text/metadata,
identities, linked AI input/output/tool traces, AI job results, side conversations,
ratings, linked internal chat content and unpublished knowledge suggestions.
Conversation identity links are replaced with anonymous contacts; internal FK
rows remain as tombstones. Subject contacts are scrubbed and blocked. The request
record is the durable audit trail; activity events expose only request id/kind.
Late message/AI completion and stale contact/conversation edits are guarded by
Postgres triggers. AI runs from triage, reply, copilot and knowledge extraction
carry conversation_id at creation; ad-hoc AI input without a subject link cannot
be attributed automatically. Review copied data in manually authored knowledge,
engineering systems, outbox/dead-letter payloads, logs, external provider stores,
backups and legal holds in the controller's erasure procedure. This endpoint is
not a claim that every free-text copy in every integrated system can be located.

Requests of employees (TMS-84) share the table, the worker and the sweep, but have
their own endpoints under `/v1/work/privacy`, which also need `tenant.work.admin`;
the endpoints here never return them. See `docs/work/kisisel-veri.md`.

Retention is opt-in: PUT `retention` with conversation_days, attachment_days,
ai_log_days (0 disables a category) and action `anonymize` or `delete`. Only closed
conversations older than closed_at qualify. Both actions permanently dispose
content and unlink the subject; delete also hides the FK tombstone. Open
conversations are preserved. Attachment and AI trace retention are independent;
AI cost/token metadata stays for billing. Storage/search deletion errors leave a
request unfinished for retry. The same metadata keys permit idempotent retries.
Search documents are removed synchronously; future index rebuilds read scrubbed
records. Complete deployment acceptance must include a real S3 version purge and
Meilisearch check with the production versions and permissions.

Consent records are append-only through the API: purpose, granted,
notice_version, source and authenticated recorder. Revocation adds a false record;
it does not rewrite history. `/processing-inventory` is a Turkish VERBİS-friendly
draft. The controller must complete recipient/processor, transfer and legal basis
information and approve its actual privacy notice/DPA/subprocessor list.
Widget notice, cookie choices and legal page UI are owned by the frontend stream.

## Organization SSO/SCIM (CF-128)

Reading `/v1/tenant/security/sso` needs tenant.settings.write. Changing it, its
domains or the SCIM token also needs the organization owner role and a recent
step-up (password or passkey); an owner without either sets one up first. Grant the boolean
`security.sso` feature through an enterprise plan or entitlement override; it is
not enabled on every plan by migration. Client secrets are AES-GCM encrypted and
never returned. OIDC uses authorization code, S256 PKCE, a stored nonce and
RS256 signature/issuer/audience/expiry validation through platform/oidc.
SAML uses crewjam/saml v0.5.1 and uploaded IdP metadata, validates signed assertions
and InResponseTo; unsolicited IdP-initiated logins are rejected. Configure the
exact SP entity ID and ACS from the metadata endpoint. Encrypted SAML assertions
and signed SP AuthnRequests require an SP key/certificate extension; configure
signed, unencrypted IdP assertions for this version.

GET `/v1/public/sso/{organizationUUID}/start` sets a secure HttpOnly browser-bound
state cookie and returns authorization_url. OIDC uses the GET callback; SAML the
POST callback. A five-minute database state is consumed once. HTTPS is required,
including local IdP acceptance tests. PUBLIC callback URLs use AUTH_FRONTEND_URL
plus `/api/v1/public/sso/...` (same-origin BFF); preserve Set-Cookie, Cookie, form
bodies and query strings in that proxy. A frontend SSO entry flow must implement
this exchange before enabling enforced SSO. The API requires an SSO-authenticated
organization session to enable enforcement, proving an administrator can sign in first.

Successful sign-in requires an active member. The IdP subject is looked up in the
linked identities first; an unknown subject can be linked once through a verified
e-mail domain (see below). SCIM externalId must equal the OIDC `sub`, the Entra
`oid` or the SAML NameID (stable immutable subject).
Tokens are deliberately organization-only and short-lived, with no global refresh
or platform/personal API privileges. They cannot authorize another organization
on the same global account. Reauthenticate through the IdP when they expire.
An e-mail address alone never links an account at callback; its domain must be
verified by the organization. Provisioning credentials are a
trusted organization administration capability; audit issuance and rotation.

### Providers, e-mail domains and direct sign-in (TMS-3)

`provider` selects how OIDC is configured. `entra` takes only the tenant ID (GUID;
`common` and similar aliases are rejected), derives the endpoints and identifies
people by `oid`; the address counts only when Entra confirms the domain owner.
Enable the optional ID token claims `email` and `xms_edov` in the app registration,
otherwise members are not matched and direct sign-in stays off. `generic` reads
missing endpoints from the issuer's discovery document and trusts the address only
when `email_verified` is true. In Entra, register a web app with the redirect URI
shown in the security settings.

Domains are managed under `/v1/tenant/security/sso/domains` (at most 20). Add the
TXT record `_clickfix-sso.<domain>` with the value returned by the API, then call
`verify`. A verified domain belongs to one organization. DNS is read only at
verification: remove a domain here when the organization gives it up. Changing the
protocol, provider, issuer, endpoints or SAML metadata resets verification until the
owner verifies the domains again.

An unknown subject is linked when its address is in a verified domain and belongs to
an existing member. Nobody becomes a member through SSO; other addresses are
rejected. The login page finds the organization by e-mail domain through POST
`/v1/public/sso/discover`, which never tells whether an account exists. The BFF
opens a panel session without a password only when the account's own e-mail domain
is verified by the organization, the provider vouches for that same address and the
account has no platform access. SAML vouches for no address. Everyone else signs in
to ClickFix first and then verifies with the IdP. ClickFix's own two-factor code is
not asked on a direct sign-in; require MFA in the IdP.

Known limits:

- Entra sign-in is covered by tests with a fake provider only. It has not been tried
  with a real Entra tenant yet; do that before an organization relies on it.
- Disabling an account at the IdP blocks new SSO sign-ins but does not end a panel
  session that is already open. Remove the member in ClickFix, or deprovision
  through SCIM, to cut access to the organization.
- A linked subject cannot be reset yet. A recreated Entra account has a new `oid`
  and is rejected until the old link is removed.
- Entra provisioning maps SCIM `externalId` to `mailNickname` by default. Map it to
  `objectId`, otherwise SCIM records do not match the sign-in identity.

SSO changes are recorded in the activity log and published through the outbox as
`security.sso_*` events; payloads carry no secret or e-mail address.

POST `/v1/tenant/security/scim-token` returns a high-entropy token once; only its
SHA-256 hash is stored. Rotation invalidates the old token immediately. The SCIM
base path is `/v1/scim/{organizationUUID}/v2`. Users and Groups support paged list,
GET, POST, PUT, PATCH and DELETE with SCIM envelopes. UserName/externalId equality
filters are supported. User mutations change organization membership active;
global names/email/password and external subject are not editable through an
organization. Deprovisioning removes membership and team memberships without
changing the global user. Owner/admin deprovision is rejected to prevent lockout.
Group PUT replaces provisioned members; PATCH supports displayName and member
arrays. Groups support displayName/externalId equality filters and member value
filters for PATCH removal. Other filter expressions return 400; configure the
IdP to send supported operations. Bulk, password changes, sorting and ETags are
explicitly unsupported. Deleting referenced teams can return conflict.

Enforced SSO and IP policies are checked after organization resolution, including
cache hits. IP rules use CIDRs and direct TCP peers by default; arbitrary forwarded
headers are ignored. For Dokploy/BFF, set SSO_TRUSTED_PROXY_CIDRS to the exact
trusted proxy subnet(s). Each proxy must append/overwrite X-Forwarded-For correctly.
A trusted hop walks the chain from right to left. Do not trust 0.0.0.0/0 or a
client-controlled network. Public start is rate limited (30/minute/peer), SCIM
120/minute/organization. Expired SSO state cleanup runs every 15 minutes.
