# iOS App

This is a small SwiftUI app for the native sign-in flow.

It uses:

- the Strava app first when installed
- `ASWebAuthenticationSession` as the fallback when Strava is unavailable
- the backend mobile endpoints added in this repo
- a custom callback URL scheme: `weirdstats://auth/strava`
- Keychain for the backend bearer token

## Backend

Run the server with a reachable base URL so Strava can call back into:

```bash
BASE_URL=weirdstats.com
STRAVA_CLIENT_ID=...
STRAVA_CLIENT_SECRET=...
go run ./cmd/weirdstats
```

`MOBILE_APP_REDIRECT_URL` is optional because the app passes `weirdstats://auth/strava` as `app_redirect` when it starts the mobile flow. The backend normalizes `BASE_URL=weirdstats.com` to `https://weirdstats.com` automatically.

## Generate the Xcode Project

From the repo root:

```bash
xcodegen generate --spec ios/project.yml
open ios/WeirdStats.xcodeproj
```

## CI and TestFlight

The [iOS workflow](../.github/workflows/ios.yml) uses GitHub's `xcode-27` runner
with Xcode 27.2 and regenerates the project from `project.yml` on every run.
Both archives must use the iOS 27+ device SDK and retain the iOS 17.0 minimum.
It uses native `xcodebuild` signing and upload; Fastlane is not required.

| Trigger | Result |
| --- | --- |
| iOS changes in a pull request or push to `main` | Validate signing configuration logic, build for the simulator, and archive Release without signing |
| Push an `ios/vMAJOR.MINOR.PATCH` tag | Run the build checks, sign a Release archive, and upload to App Store Connect for TestFlight |
| Actions → iOS → Run workflow | Run the build checks; select `publish` to also upload |

Uploads are serialized and are never cancelled by a newer upload. The upload
job uses the `testflight` GitHub environment. PR builds do not receive signing
credentials. Debug symbols are retained as workflow artifacts for 30 days.

### First-time Apple setup

1. In your paid Apple Developer account, register the explicit App ID
   `com.potomushto.weirdstats`, then create an iOS app record with that bundle ID in
   [App Store Connect](https://appstoreconnect.apple.com/). Keep the bundle ID
   consistent with `project.yml` and `scripts/signing_metadata.py`.
2. Create an **Apple Distribution** certificate. Export the certificate **with
   its private key** from Keychain Access as a password-protected `.p12` file.
   The Apple Development certificate used for local device builds is insufficient.
3. Create an **App Store Connect distribution provisioning profile** for
   `com.potomushto.weirdstats` and that distribution certificate. Download the
   `.mobileprovision` file. CI checks its app ID, team, type, and expiry.
   See [Apple's manual signing instructions](https://help.apple.com/xcode/mac/current/en.lproj/devcac6ab5b3.html).
4. In App Store Connect → Users and Access → Integrations → App Store Connect
   API → Team Keys, generate a **team API key** with **App Manager** access.
   Download its `.p8` private key and note the key ID and issuer ID.
   This workflow expects a team key with an issuer ID, not an individual key.
   See [Apple's API key setup](https://developer.apple.com/help/app-store-connect/get-started/app-store-connect-api/).
5. In the app's TestFlight tab, create an internal testing group and enable
   **automatic distribution**. Add your internal testers there. After an upload,
   Apple must process the build before it appears in TestFlight. External testing
   needs its own tester group, beta information, and Apple's beta review.
   See [internal testing setup](https://developer.apple.com/help/app-store-connect/test-a-beta-version/add-internal-testers/).

### GitHub configuration

Create an environment named `testflight` in repository Settings → Environments.
Add the following environment variable and secrets (repository-level values also
work). Never commit the signing files or paste private keys into workflow YAML.
The temporary keychain password is generated during each run.

| Name | Kind | Value |
| --- | --- | --- |
| `APPLE_TEAM_ID` | Variable | Your Apple Developer team ID |
| `APPLE_DISTRIBUTION_CERTIFICATE_BASE64` | Secret | Base64 of the exported distribution `.p12`, including its private key |
| `APPLE_DISTRIBUTION_CERTIFICATE_PASSWORD` | Secret | Password used when exporting the `.p12` |
| `APPLE_PROVISIONING_PROFILE_BASE64` | Secret | Base64 of the matching App Store Connect `.mobileprovision` |
| `APP_STORE_CONNECT_KEY_ID` | Secret | Team API key ID |
| `APP_STORE_CONNECT_ISSUER_ID` | Secret | Team API issuer ID |
| `APP_STORE_CONNECT_PRIVATE_KEY` | Secret | Entire raw `.p8` file, including BEGIN/END lines; do not base64 this value |

For example, on macOS, after creating the environment:

```bash
gh variable set APPLE_TEAM_ID --repo ptmt/weirdstats --env testflight --body YOUR_TEAM_ID
base64 -i /path/to/distribution.p12 | gh secret set APPLE_DISTRIBUTION_CERTIFICATE_BASE64 --repo ptmt/weirdstats --env testflight
base64 -i /path/to/app-store.mobileprovision | gh secret set APPLE_PROVISIONING_PROFILE_BASE64 --repo ptmt/weirdstats --env testflight
gh secret set APP_STORE_CONNECT_PRIVATE_KEY --repo ptmt/weirdstats --env testflight < /path/to/AuthKey.p8
gh secret set APPLE_DISTRIBUTION_CERTIFICATE_PASSWORD --repo ptmt/weirdstats --env testflight
gh secret set APP_STORE_CONNECT_KEY_ID --repo ptmt/weirdstats --env testflight
gh secret set APP_STORE_CONNECT_ISSUER_ID --repo ptmt/weirdstats --env testflight
```

The last three commands prompt for values so they need not appear in shell
history. Renew expired certificates/profiles in Apple Developer and replace the
corresponding secrets. The credential import follows
[GitHub's macOS signing guidance](https://docs.github.com/en/actions/how-tos/deploy/deploy-to-third-party-platforms/sign-xcode-applications).

### Publish a build

After merging the workflow into `main` and configuring the credentials:

```bash
# Upload the version configured in ios/project.yml:
gh workflow run ios.yml --repo ptmt/weirdstats --ref main -f publish=true

# Or publish a particular version from the current commit:
git tag ios/v0.1.0
git push origin ios/v0.1.0
```

Tag releases take their marketing version from the tag; manual runs use
`MARKETING_VERSION` in `project.yml`. Every upload uses
`GITHUB_RUN_NUMBER.GITHUB_RUN_ATTEMPT` as its build number, so rerunning a workflow
gets a new number. Xcode's automatic version rewriting is disabled. If the app
already has builds uploaded by another process, the next build number must be
higher than the existing builds for that version.

The script uploads the archive but does not wait for Apple's processing or submit
an App Store release. A successful workflow means the upload completed; inspect
App Store Connect for processing failures. Internal testers receive the build
automatically only when their group has automatic distribution enabled.

### Distribution metadata and local checks

`Info.plist` takes both version numbers from Xcode build settings. The app includes
a 1024×1024 opaque AppIcon, iPad orientation declarations, and a privacy manifest
declaring app-local UserDefaults access (`CA92.1`) for the saved backend URL.
`ITSAppUsesNonExemptEncryption` is false because the client uses only Apple's
HTTPS/Keychain facilities; revisit that value if custom encryption is introduced.
See Apple's [required API reasons](https://developer.apple.com/documentation/bundleresources/app-privacy-configuration/nsprivacyaccessedapitypes/nsprivacyaccessedapitypereasons)
and [encryption export guidance](https://developer.apple.com/documentation/security/complying-with-encryption-export-regulations).

The AppIcon was generated with the built-in imagegen tool using the existing
wordmark as a reference, then resized to 1024×1024. Saved asset:
`WeirdStats/Assets.xcassets/AppIcon.appiconset/AppIcon.png`.
Generation prompt: “Use case: logo-brand. Asset type: iOS App Store icon, 1024x1024
square opaque PNG. Reference image: the existing WeirdStats wordmark; preserve
its bold condensed letter style and vivid purple/cyan/green/magenta gradient
identity. Create a simple icon with one large centered capital W in that gradient
on a solid near-black background, clearly legible at small sizes. The W occupies
roughly 65% of the square width and height. Flat graphic, crisp edges. Full bleed
opaque background, no rounded corners baked in, no transparency, no additional
letters, no text captions, no border, no mockup, no shadows.”

From the repo root, without signing credentials:

```bash
xcodegen generate --spec ios/project.yml
python3 -m unittest discover -s ios/scripts/tests -v
bash -n ios/scripts/testflight.sh
xcodebuild -project ios/WeirdStats.xcodeproj -scheme WeirdStats \
  -configuration Release -destination 'generic/platform=iOS' \
  -archivePath /tmp/WeirdStats.xcarchive CODE_SIGNING_ALLOWED=NO archive
```

`scripts/testflight.sh` is intended for the disposable GitHub-hosted runner; it
changes the runner's keychain search list. Apple signing and upload can only be
verified with real distribution credentials. These build checks do not exercise
Strava sign-in: the backend must remain reachable from testers' devices. Native
wire decoding is covered separately by `WeirdStatsTests`; a real Strava login and
populated route rendering still need account-backed manual verification.

## Native navigation and data

The signed-in app has four independent navigation stacks: **Activities**, **Year**,
**Facts**, and **Profile**. The last tab and selected year persist locally and reset
on sign-out. Sign-out asks for confirmation. The current year opens on this month, and a
day with effort links to its activities (`GET /api/mobile/activities?day=YYYY-MM-DD`). Activities supports native pull-to-refresh and cursor-based loading
of older activities, without a standalone refresh/sync toolbar button or routine
refresh status rows. Profile contains account/server, explicit Strava import,
import diagnostics, reconnect/retry controls and sign-out; its redundant reload
button and refresh prompt are removed. All four tabs retain pull-to-refresh.

Refresh only reads saved backend data (GET); it never starts Strava work. Initial
bootstrap, year loading and existing post-import polling are retained. The explicit
**Sync with Strava** action stays in Profile because it starts upstream import,
not a local refresh. Import counts, failures, reconnect/retry actions and the next
scheduled retry time remain there: they explain missing/incomplete data, not the
last UI refresh. Activity dates, metrics and per-activity processing badges remain.
Initial-load indicators remain only when there is no content to show.

Native pull actions await an independent task: the simulator reproduced SwiftUI
cancelling a directly awaited read when loading state changed, reporting
`cancelled` before a new HTTP request. The independent task completes the read;
existing model guards still deduplicate requests and fence account changes. Year
refresh now retains the displayed year's cache during a read/failure and suppresses
same-year overlapping requests; switching years never displays another year's data.

Verification (synthetic fixtures, no live Strava requests): Xcode 27.2/iOS 27.2,
iPhone 18 Pro, **35 XCTest/UI tests passed**, plus **8 Python distribution/UI
contract tests**. Real pull gestures on all four tabs used four-second delayed
loopback responses and verified exact GET counts, intact data and no errors.
Held transport tests cover overlapping reads, retained cache after failure and
session invalidation; existing offline UI tests retain actionable retries. UI
screenshots are exported under `~/.hermes/cache/scratch/weirdstats-refresh-evidence`.
TestFlight release evidence is recorded in `refresh-cleanup-verification.md`.

### Maps, history, and facts

- Activities renders actual stored GPS preview coordinates using iOS 17 MapKit
  `MapPolyline`, in a fixed-height card. No sample route is inserted. Missing GPS,
  virtual activities, route query failures, and older servers without route support
  have separate explanatory placeholders.
- The website uses an **effort calendar**, not a geographic annual route heatmap
  (`internal/web/templates/profile.html`). Year deliberately matches that design:
  server-side full-year aggregation and year selector with a compact annual total.
  January–December now scroll vertically as full-width, Monday-first seven-column
  month grids, with aligned numbered dates and selectable server day tooltips.
  The Year tab alone hides its navigation header; no promotional/explanatory copy
  or bulky legend appears. Dynamic Type can stack the year/total, and date targets
  grow vertically without horizontal scrolling. The same server function
  owns timezone, normalized effort/moving-hour fallback, future-day handling and
  intensity levels. It does not aggregate only the currently loaded feed page.
- Colour is reserved for facts: each uses the colour stored by the server, in the
  feed, lists and on the route map. A feed card shows one fact, preferring records,
  then coffee stops and landmarks. Optional map lookups that are pending or failed
  show only a small icon.
- Facts displays actual cached detected facts grouped by source activity. Older
  pages can be loaded explicitly; this is a progressively loaded collection, not
  a claimed account-wide total. Pending processing, unavailable legacy support
  and read failures are distinguished. No facts are synthesized from counters.

The existing authenticated `GET /api/mobile/activities` endpoint now includes
`route`, `route_status`, `facts`, and `facts_status` per activity. The optional
`year=YYYY` query filters the page and returns `history` (the shared website
`ContributionData` wire representation) plus owner-scoped `years`. Existing
clients remain compatible. `history` uses the website struct's capitalized keys;
activity JSON uses the existing snake_case convention. Invalid/future years
return 400. Bearer/session authentication and all ownership checks stay server-side.
Route/fact lookups use IDs from the authenticated user's scoped activity page.
No additional Strava requests, credentials, or permissions are introduced.

Deploy the backend and app together for the new fields. Against an older server,
the app shows honest unsupported states rather than invented routes/history/facts.

### Per-activity details

Every Activities card and every fact row opens its own independently fetched
native detail screen (not a reused feed preview). Facts open with the associated
segment/location highlighted. `GET /api/mobile/activities/{id}` is a new,
owner-authenticated read-only endpoint with `Cache-Control: no-store`; another
user's IDs and missing IDs both return 404. Deploy this backend change before
expecting populated detail screens in the distributed app.

The detail screen includes:

- The complete stored GPS route in an interactive MapKit section, start/finish,
  stored stop annotations, and selectable fact paths/locations. There is an
  explicit no-GPS/virtual state; no routes are generated or substituted.
- Date/time, activity type, distance and moving duration; website-formatted
  speed/pace when distance and moving time exist; average HR/power only when
  positive stored values exist. Elevation and elapsed duration are **not** in
  the current storage model, so the app does not invent or display them.
- Actual stored detected facts and segment summaries, stop durations/timing,
  light/crossing classification, and website GPS-derived ride quarter splits
  when the existing website pacing model considers the trace sufficient.
- Independent loading, generic/private error messages, pull-to-refresh and retry.
  A 404 explains missing/unowned/older-backend possibilities. Missing processing
  is distinguished from processed-empty results.

Detail requests are invalidated by navigation cancellation, a newer detail
selection, logout, or account replacement. OAuth reconnect checks the session
generation after both asynchronous stages before saving a credential; logout
invalidates authentication and cancels the broker. Session replacement invalidates
all previous feed/history/detail requests before loading the new account.

### Tests and simulator evidence

```bash
xcodegen generate --spec ios/project.yml
xcodebuild -project ios/WeirdStats.xcodeproj -scheme WeirdStats \
  -destination 'platform=iOS Simulator,name=iPhone 18 Pro' \
  -derivedDataPath "$HOME/.hermes/cache/scratch/weirdstats-build" \
  CODE_SIGNING_ALLOWED=NO test
go test ./...
```

`WeirdStatsTests` covers wire decoding, legacy fields, GPS validation, independent
history/detail errors/loading, detail ID validation and selection races, cancellation,
logout during both OAuth stages, and old refresh completion after session replacement.
`WeirdStatsUITests` exercises all four tabs and persistence across relaunch. It also
runs a loopback HTTP server **in the test target only** with explicitly synthetic
ride fixtures, then opens both activity cards and a fact into separate detail
screens, capturing a route and no-GPS screen. Those screenshots are fixture UI
proof, not personal-account data or deployed-backend validation. DEBUG-only
`--ui-test-server`/`--ui-test-token` arguments inject the test server/token in memory
without saving or clearing user credentials. Release ignores these arguments.
The DEBUG-only
`--ui-test-empty` launch argument exposes an **empty** signed-in shell for UI tests:
it supplies no token, GPS route, activity or fact and makes no authenticated API
requests. Release builds ignore this argument. Screenshot evidence from that mode
verifies navigation/empty states, not a real Strava account or map tiles. A real
account login is still needed to manually verify populated GPS cards against the
deployed backend; no test-only credentials or fabricated account data are bundled.

## Notes

- The sign-in flow asks the backend for signed launch URLs, opens `strava://oauth/mobile/authorize` when possible, and falls back to `ASWebAuthenticationSession` with the Strava web authorize URL.
- The backend still owns the real OAuth callback at `https://weirdstats.com/connect/strava/mobile/callback`, so you do not need universal links or an app-owned HTTPS callback for this app.
- `SFSafariViewController` is still not used here.
- The app expects the backend to expose:
  - `GET /connect/strava/mobile`
  - `GET /connect/strava/mobile/callback`
  - `POST /api/mobile/session/exchange`
  - `GET /api/mobile/me`
  - `GET /api/mobile/activities`
