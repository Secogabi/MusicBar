# MusicBar 0.9.3

A lightweight, open-source music widget for Windows and Linux. MusicBar displays the active media session, artwork, playback controls, progress, per-player volume where available, and a sound-level indicator. The native Windows widget has a compact borderless rounded card and a custom taskbar icon.

![Browser interface with simulated media and original demonstration lyrics](preview.png)

## Run

- **Windows 10/11 x64:** double-click `MusicBar.exe`. No SDK, browser or installation is required. Uses Windows media APIs and the built-in Windows PowerShell internally. The binary is unsigned; verify the checksums and source before running.
- **Linux x64:** run `./MusicBar-linux` (if needed, first `chmod +x MusicBar-linux`). Requires an installed Chromium-based browser, D-Bus (`dbus-send`), and an MPRIS-compatible player. `wmctrl`, `xprop` and `xdotool` provide X11 window integration. Wayland always-on-top is not supported. Some window managers may refuse overlay requests.

Close older versions before starting the new one. On Windows, MusicBar now waits in the notification area until the Spotify desktop process starts; use the tray icon to show the widget manually for other media players. Play a song in Spotify or another supported player. The cover is read from the media session first. If no usable thumbnail is supplied, online lookup is enabled by default: MusicBar searches Apple’s BR/US catalog, then MusicBrainz and Cover Art Archive, followed by album-and-artist searches and a Portuguese catalog fallback. Disable this in the gear menu (Online cover lookup) to prevent catalog searches. A note placeholder is shown if no credible match is available. Album artwork belongs to its respective rights holders and is not covered by the software license. Per-player volume on Windows is limited to Spotify audio sessions; Linux uses MPRIS volume where supported.

## What's new in 0.9.3 — cleaner synchronized lyrics

- The separate side panel now has a pure black background, rounded corners and only the previous, current and next lyric lines. The current line is white; surrounding lines are dimmed. The player’s **Lyrics** button opens and closes it. Loading and unavailable messages appear only when no synchronized text exists. Instrumental gaps stay blank.
- The Windows media helper timestamps each position before reading artwork and audio levels; the playback clock compensates for that delay. Linux samples position before volume/artwork processing, and the browser receives an extrapolated position. Tiny backward clock corrections no longer flash the previous line while playing; real seeks, pauses and track/edition changes reset or reconcile the position.
- A pending seek is protected against stale in-flight polling for up to 1.5 seconds; the actual player position takes precedence after confirmation or timeout. Lyrics requests are keyed by song, artist, player, album and rounded duration; matching synchronized records with equal metadata scores prefer the closest duration.
- The native player design, cover lookup, tray behavior, lightweight rendering, and existing controls are retained. Lyrics are line-synchronized, not word-synchronized, and availability and timing depend on LRCLIB and the media player.
- Validation: all 27 Go tests passed on Linux, Go vet passed for Windows and Linux, Windows test binary cross-compiled, and both x64 release executables built. The actual embedded browser UI was opened against the local demonstration backend; tests checked the black panel, hidden service text, pause, backward/forward seek, track switching and closing/reopening without JavaScript errors. The included preview shows that demo with original sample lyrics. Native Windows rendering and actual Spotify/LRCLIB synchronization still need real Windows testing.

## What's new in 0.9.2 — performance-only update

- Native Windows renderer reuses its two GDI bitmap surfaces while the physical window size is unchanged. Releases those surfaces when hidden/minimized and recreates them on demand. It caches the rounded alpha mask and uses integer-only compositing for fully expanded frames. Supersampling remains 2x; the existing animated compositor and motion curves are preserved.
- No redundant repaint for a settled paused/empty widget when visible content is unchanged; checks still detect media, settings, cover and lyric updates. Existing active animation and playback cadences remain targeted at 16 ms and 30 ms. Hidden/minimized window timers use 1 s for Spotify presence detection. The player position, always-on-top behavior, tray, artwork providers, lyrics and real-time volume behavior are retained.
- Native media polling remains 450 ms while visible and becomes 2 s when hidden/minimized, with an immediate refresh request upon a visibility change. The PowerShell helper sends album artwork only when it changes; the Go process reuses it for the matching media identity. Missing-thumbnail status logging avoids repeated writes for the same track.
- The separate Windows volume helper starts when the widget is shown and exits after 30 seconds continuously hidden/minimized. It warms up again on restore; the first actual audio write may wait for helper startup after a long hidden period. Volume drag remains asynchronous and latest-value-wins.
- Linux browser polling slows while hidden and avoids unnecessary lyric rendering. Visible polling cadence, HTML layout, CSS and animation durations are unchanged.
- Verification: 22 Go tests passed on Linux, including exact pixel comparison of the expanded compositing stage across five sizes/layouts. Go vet passed on both targets; Windows test binary cross-compiled; both release binaries built. JavaScript syntax and local Linux headless demo media/lyrics endpoints passed. Actual Windows UI, PowerShell integration, memory/CPU use and player latency require real Windows testing.
- Isolated compositor benchmark on Linux amd64 (AMD EPYC, GOMAXPROCS=2, three 400 ms runs): median 0.982 ms/frame before, 0.465 ms/frame after, about 53% lower time in this stage. This is not a measured reduction in total application CPU use. The hidden polling rate is approximately 77.5% lower by design, not a measured whole-app resource saving. No animation quality, layout or asset changes were made; the included preview is the existing simulated browser screenshot.

## What's new in 0.9.1

- Artwork lookup now falls back to the exact album and artist, using album searches in Apple BR/US and MusicBrainz releases, and tries the Portuguese Apple catalog when other lookups fail. Track matching handles common remaster suffixes and more collaboration separators while keeping distinct live versions separate.
- Validates complete image decoding before accepting an online cover; upgrades supported legacy HTTP artwork links to HTTPS; keeps up to 16 successful covers in memory, retries failed lookups and allows extra time for fallback queries. Existing online-cover opt-outs are respected.
- Windows thumbnail cache includes the album, allows a longer read timeout, and rejects unsupported raw encodings instead of caching them as JPEG. No change to visual layout, tray, playback, volume or lyrics features. The preview remains the earlier browser demo, not a screenshot of a native Windows run.
- Tests use simulated catalog responses; actual Spotify thumbnail availability and catalog coverage are not guaranteed. Online fallback can still fail if the original artwork is not available or the catalog is inaccessible.

## What's new in 0.9.0 (Windows)

- MusicBar runs in the notification area (the arrow next to the Windows clock). It starts hidden if Spotify is not running, shows automatically when Spotify starts (including if already running), and hides when Spotify fully exits. Spotify is detected by local process enumeration roughly once per second, not by reading the window title or waiting for a song. Spotify minimized to its own tray still counts as running; browser playback is not an automatic trigger.
- The widget's last dragged screen position is stored locally in `settings.json` and restored on the next appearance, including after restarting MusicBar. Coordinates are clamped to a connected monitor's working area if the display configuration changes. Older releases did not save coordinates, so move the widget once in 0.9.0. The player's anchor is saved separately from the lyrics panel offset.
- The minus button still minimizes to the Windows taskbar. The X button now hides to the tray instead of ending the process. Clicking the tray icon toggles visibility. Manual hiding or minimizing is respected until Spotify closes and starts again, or the widget is manually restored. Right-click the tray icon for Show, Hide, Start with Windows, or Exit MusicBar. Exit fully terminates the application. Start with Windows is optional, off unless explicitly enabled in the tray menu, and uses a per-user Run entry pointing to the current executable; keep the file in a permanent location if enabling it. Disable the setting before removing the executable.
- The native widget stays topmost when visible, retains previous media, artwork, volume and lyrics functionality, and uses a slower repaint timer while hidden. A second copy of this version requests the existing instance to show. The tray icon is re-registered after Explorer restarts where possible. Linux retains the previous browser/X11 behavior and does not receive Windows tray or automatic Spotify visibility features.
- Cross-compilation for Windows/Linux and all 15 Go tests passed, including two new tests for Spotify-presence transitions and position clamping. Go vet passed on both targets. The actual Windows tray, process detection, startup registry integration, monitor handling and animations have not been tested in a live Windows session. The preview is the unchanged browser demo interface, not a live Windows tray screenshot.

## What's new in 0.8.0

- Click **Lyrics** on the widget to open a compact panel beside the player; click it again to hide it (the separate close control was removed in 0.9.3). On Windows the native panel opens on the right, or on the left when there is sufficient space there instead. On Linux the browser layout is responsive and requests a wider X11 window.
- The current line is emphasized, with the previous and next lines dimmed. The highlight follows playback position, including pause and seeking, and transitions smoothly. Synchronization is line-by-line, not individual words. No fake timing is generated for untimed lyrics.
- Spotify's public API does not expose lyrics. The panel instead queries [LRCLIB](https://lrclib.net/docs) using the current title, artist, album and duration, only while the lyrics panel is requested. Exact lookup is followed by a matching search when needed. A missing timed lyric is reported explicitly. No login or Spotify token is needed.
- Searches are asynchronous, canceled when switching tracks or closing the panel, paced, and cached for the current track in memory. No song lyrics are bundled, written to disk or licensed by the software's MIT license. Lyrics remain subject to the respective rights holders and service terms. Review those terms and configure the application's public project URL in the LRCLIB user agent before a public release.
- The compact player, real-time volume drag, artwork lookup, and always-on-top policy remain in place.

## Previous changes (0.7.0)

- Volume changes are sent while dragging, not only when releasing. On Windows, a dedicated Core Audio helper avoids waiting for media metadata and thumbnail requests; a bounded latest-value queue discards obsolete intermediate positions. Linux sends live changes through MPRIS using a separate worker. Actual latency depends on the OS and player.
- Online cover lookup defaults to on for new and migrated installations. The first launch of this release enables the setting even if an older version stored it as off; subsequent choices are preserved. The option is available on both platforms.
- Improved cover matching for accents and featured artists, album-aware scoring, regional search fallback and an additional MusicBrainz/Cover Art Archive lookup. Obsolete searches are canceled when a new lookup starts. The service calls are paced, and images are kept in memory only.
- Native visual design, animations, and always-on-top behavior are unchanged.

## Previous changes (0.6.0)

- Always-on-top display policy. Maximized windows and ordinary fullscreen windows no longer trigger automatic hiding. Old auto-hide preferences are migrated to the new policy.
- Manual minimize with the minus button or the operating system's taskbar controls. In 0.9.0 Windows also restores on a new Spotify launch, or via the tray; otherwise manual minimize is respected.
- Windows restores with a 320 ms eased scale/fade/slide motion and minimizes with a 230 ms eased collapse. Native taskbar controls may also use Windows' own animation.
- Spring-like button feedback, eased hover highlights, smoothed progress/volume changes, sliding/fading track text and fade-in artwork.
- Windows animation timer targets approximately 60 Hz during short transitions; playback painting is throttled and idle updates are slower. Actual frame rate depends on the system.
- Animations can be disabled in settings. Existing size, opacity, optional artwork lookup, taskbar icon and media controls are preserved.

Windows overlay uses ordinary topmost window APIs, does not inject into games, and cannot guarantee visibility over exclusive fullscreen games, secure desktop/UAC prompts, lock screens, or protected/system surfaces. Linux uses X11 window-manager requests, not the Windows native renderer; animation and stacking may differ.

## Development

Go 1.23+. Run from `src`:

```sh
go test ./...
go vet ./...
GOOS=windows GOARCH=amd64 go vet ./...
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o ../MusicBar-linux .
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags='-s -w -H windowsgui' -o ../MusicBar.exe .
```

The included icon resource can be regenerated with `python make_icon_resource.py` if clang is available. GitHub Actions builds both platforms. `SHA256SUMS.txt` lists binary checksums.

## Verification and limitations

Both x64 binaries compiled successfully. Go tests (including timed lyric parsing, track matching, and simulated fallback responses), Go vet on Linux and Windows targets, and JavaScript syntax checks passed. The browser lyrics UI was exercised with simulated responses. A real browser-to-backend test was blocked by the test environment. Live LRCLIB access and native Windows lyrics rendering have not been verified. The online search fallback was tested with simulated HTTP responses, not live catalogs. The volume queue and stale-poll reconciliation were tested in Go; actual audio latency and the PowerShell/Core Audio helper were not tested on Windows. Native Windows rendering and real Linux media integration still require testing on the respective desktop platforms. The preview is a screenshot of the browser interface with simulated media responses and original example lyrics; it is not a native Windows screenshot. Actual media data depends on the player; there is no guarantee every track has artwork or exposes audio controls. Real backdrop blur is not implemented.

No accounts, advertisements or analytics. Settings are stored locally. The Linux browser interface uses a random loopback port and token. Online cover lookup is on by default and can be disabled. When enabled, song titles and artist names are sent to the catalog providers and artwork requests expose the usual network information (such as IP address). No account or API key is required. `--demo` uses simulated media and produces no audio.

## Open source

The entire application source (including the media helper, renderer, browser interface and build workflow) is provided under the MIT license. Publish the contents of the source archive as a public repository, and attach the binaries separately under GitHub Releases. Do not upload your personal settings or credentials. External catalog services have their own terms and rate limits; review them before distributing the application widely. See [Apple Search API](https://performance-partners.apple.com/search-api), [MusicBrainz API](https://musicbrainz.org/doc/MusicBrainz_API), and [Cover Art Archive API](https://musicbrainz.org/doc/Cover_Art_Archive/API).

Not affiliated with Spotify, Apple, MusicBrainz, LRCLIB or Microsoft.
