# subtitle-tools

CLI toolkit for extracting, converting, fixing, and translating subtitles.

## Install

```bash
go install github.com/adrianmusante/subtitle-tools/cmd/subtitle-tools@latest
```

Alternatively, download a pre-built binary from [GitHub Releases](https://github.com/adrianmusante/subtitle-tools/releases) and place it on your `PATH`.

## CLI Reference

Command-line tools for working with subtitle file.

### Top-level

General flags for `subtitle-tools`

Flags:

| Flag            | Environment variable     | Description                       | Type | Default |
|-----------------|--------------------------|-----------------------------------|------|---------|
| `-h, --help`    |                          | Show help for `subtitle-tools`    | bool | `false` |
| `-v, --verbose` | `SUBTITLE_TOOLS_VERBOSE` | Enable verbose (debug) logging    | bool | `false` |
| `--version`     |                          | Show version for `subtitle-tools` | bool | `false` |

Usage:

```text
subtitle-tools [flags]
subtitle-tools [command]
```

### convert

Converts `.ass` and `.ssa` subtitle files to clean `.srt`.

Features:
- plain text output: strips all ASS override tags and inline `{...}` comments, converts `\N` to line breaks, and converts `\n`/`\h` to spaces.
- 4-layer OP/ED, song, and karaoke filtering:
  - technical layer: always removes `Comment:` events, vector drawings (`\p1`+), and Aegisub FX/templater effects (`fx`, `karaoke`, `template*`, `code*`). Karaoke-tagged events (`\k`, `\K`, `\kf`, `\ko`, `\kt`) are removed by default.
  - style/actor layer: matches OP/ED, insert song, lyric, romaji/kanji, and credit style or actor names (e.g. `Shadow-OP-ENG`, `INS07-JP`, `ED2`, `Song-3`).
  - animation burst layer: detects temporal clusters within each style made of dense overlapping or frame-by-frame positioned/animated fragments, preserving unrelated readable signs that share the same style.
  - unlabelled song block layer: conservatively auto-drops song-like temporal clusters in opaque/auto-generated styles (e.g. `Q4`, `Q9`, `Style2`) when typography and content signals agree (music symbols, Japanese/CJK script in a Latin dialogue track, or sharp punctuation drop relative to the dominant dialogue style), while preserving positioned signs, recurring dialogue styles, and semantic style names (emitting a `WARN` log with `--exclude-style` guidance for borderline or semantic-style song blocks).
- sign/caption handling: keeps readable on-screen signs and captions (`Sign`, `Caption`, `\pos`/`\move`) only when they do not overlap spoken dialogue (`--signs auto`), or keeps/strips all of them (`keep`, `strip`), while deduplicating stacked ASS render layers with identical timestamps and text.
- default `fix` pass: runs the default `fix` pipeline (sort, overlap merge, dedupe, balanced wrapping, HTML style strip) on the converted output unless `--no-fix` is passed.

#### Usage:

```text
subtitle-tools convert [flags] <input-file>
```

Flags:

| Flag              | Environment variable     | Description                                                                             | Type     | Default |
|-------------------|--------------------------|-----------------------------------------------------------------------------------------|----------|---------|
| `--dry-run`       | `SUBTITLE_TOOLS_DRY_RUN` | Write output to a temporary file and do not create the final output file                | bool     | `false` |
| `--exclude-style` |                          | ASS style name(s) to exclude (comma-separated or repeatable)                            | strings  |         |
| `--include-style` |                          | ASS style name(s) to force-include as dialogue (comma-separated or repeatable)          | strings  |         |
| `--keep-songs`    |                          | Keep opening, ending, insert song, and karaoke lyric events                             | bool     | `false` |
| `--no-fix`        |                          | Skip running the default fix pipeline after converting                                  | bool     | `false` |
| `-o, --output`    |                          | Output `.srt` file path (defaults to `<input-stem>.srt`)                                | string   |         |
| `--overwrite`     |                          | Overwrite output file if it already exists                                              | bool     | `false` |
| `--signs`         |                          | On-screen sign/caption handling: `auto`, `keep`, or `strip`                             | string   | `auto`  |
| `-w, --workdir`   | `SUBTITLE_TOOLS_WORKDIR` | Working directory base; unique subdirectory per run                                     | string   |         |

Behavior:
- If `-o/--output` is omitted, `convert` writes `<input-stem>.srt` next to the input file.
- By default, `convert` refuses to overwrite an existing output file. Pass `--overwrite` to replace it.
- If filtering leaves zero cues (for example, a Signs & Songs track), `convert` exits with an error and does not write an empty `.srt` file.
- Use `-v/--verbose` to inspect per-style keep/drop counts and drop reasons.

Examples:

```bash
subtitle-tools convert episode.ass
subtitle-tools convert -o clean.srt --signs strip episode.ass
subtitle-tools convert --keep-songs --include-style Sign episode.ass
subtitle-tools convert -v --dry-run episode.ass
```

### extract

Extracts text subtitle tracks from `.mkv` files without external dependencies (`ffmpeg` or `mkvextract` are not required).

Supported codecs:
- `S_TEXT/UTF8` (`.srt`)
- `S_TEXT/ASS` (`.ass`, preserves original `ReadOrder`)
- `S_TEXT/SSA` (`.ssa`)
- `S_TEXT/WEBVTT` (`.vtt`)

Bitmap subtitle tracks (such as `S_HDMV/PGS` and `S_VOBSUB`) are shown in `--list` and skipped with a warning during default extraction.

#### Usage:

```text
subtitle-tools extract [flags] <input-file>
```

Flags:

| Flag                | Environment variable     | Description                                                                             | Type    | Default |
|---------------------|--------------------------|-----------------------------------------------------------------------------------------|---------|---------|
| `--dry-run`         | `SUBTITLE_TOOLS_DRY_RUN` | Write extracted files to a temporary directory without modifying the destination        | bool    | `false` |
| `--json`            |                          | Output track list as JSON (requires `--list`)                                           | bool    | `false` |
| `--lang`            |                          | Language code(s) to extract (comma-separated or repeatable, e.g. `en`, `es`, `es-419`, `es-MX`, `spl`) | strings |         |
| `-l, --list`        |                          | List subtitle tracks in the MKV without extracting                                      | bool    | `false` |
| `-o, --output`      |                          | Output file path (only valid when extracting a single track)                            | string  |         |
| `-d, --output-dir`  |                          | Output directory for extracted files (defaults to input file directory)                 | string  |         |
| `--overwrite`       |                          | Overwrite output file(s) if they already exist                                          | bool    | `false` |
| `-t, --track`       |                          | 0-based track ID(s) to extract (comma-separated or repeatable)                          | strings |         |
| `-w, --workdir`     | `SUBTITLE_TOOLS_WORKDIR` | Working directory base; unique subdirectory per run                                     | string  |         |

Behavior:
- By default, `extract` extracts all supported text subtitle tracks in a single pass, writing files next to the input `.mkv`.
- Track IDs are 0-based stream indices across all tracks in the container (matching `ffprobe`, `mkvextract`, and Bazarr), shown in the `TRACK_ID` column of `--list`. `--list --json` includes both `track_id` (0-based) and `track_number` (native 1-based Matroska `TrackNumber`).
- Auto-generated filenames follow `<stem>.<lang>[.hi][.forced].<ext>`. When two extracted tracks would produce the same filename, `.track<N>` (using the 0-based `track_id`) is added before the extension to disambiguate them.
- Language tags are normalized to canonical short BCP-47 codes (`eng` -> `en`, `spa` -> `es`). Latin American Spanish variants and aliases (`es-MX`, `es-AR`, `es-LA`, `es-419`, `es-*`, `spl`, `ea`, `latam`) canonicalize to `es-419`, `es-ES` stays `es-ES`, and `pob` maps to `pt-BR`. Original `raw_language` and `language_ietf` values remain in `--list --json`. For generic Spanish (`spa`/`es`), `es-419` or `es-ES` is inferred from the track title when a clear regional marker is present.
- Regional `--lang` filters (such as `es-419`, `es-MX`, `spl`, `es-ES`, `en-US`, `pt-BR`) match only that canonical variant and do not match regionless tracks (`es`, `en`, `pt`). Base language filters (`es`, `en`, `en-*`) match all regional variants of that language.
- `-o/--output` and `-d/--output-dir` are mutually exclusive. `-o/--output` requires that exactly one track matches.
- By default, `extract` checks output paths before scanning clusters and refuses to overwrite existing files. Pass `--overwrite` to replace them.

Examples:

```bash
subtitle-tools extract --list movie.mkv
subtitle-tools extract --list --json movie.mkv
subtitle-tools extract movie.mkv
subtitle-tools extract --lang en,es-419 -d ./subs movie.mkv
subtitle-tools extract --track 2 -o episode.ass episode.mkv
```

### fix

Fixes common issues in `.srt` files.

Fixes:
- overlaps: subtitles sharing the same time span.
- out of order: subtitles not sorted by time.
- cue index: invalid sequence of cue indices.
- line wrap: merges continuable short lines and rewraps phrases with balanced breaks under max line length.
- style stripping: removes styling such as HTML tags (when enabled).
- HI stripping: removes hearing-impaired cues (when enabled).
- empty cues: removes subtitles with no text.
- zero-duration cues: removes orphan subtitles whose start equals end time; zero-duration cues that overlap a previous cue are merged into it via the normal overlap handling.
- decoration-only cues: removes cues that contain only decorative symbols (e.g. music notes) and no other text.
- deduplication: removes duplicated subtitles and repeated lines within a cue (dialogue/exclamation echoes may repeat at most twice only when the cue has no other spam; otherwise strict first-occurrence dedupe applies; pure single-letter/numeric spelling cues are left intact; when a cue has a real phrase, consecutive single-letter/numeric noise runs longer than 3 lines are stripped).
- time shifting: shifts all cue times by a specified duration (when enabled).

#### Usage:

```text
subtitle-tools fix [flags] <input-file>
```

Flags:

| Flag                 | Environment variable     | Description                                                                              | Type     | Default    |
|----------------------|--------------------------|------------------------------------------------------------------------------------------|----------|------------|
| `--dry-run`          | `SUBTITLE_TOOLS_DRY_RUN` | Write output to a temporary file and do not overwrite the original                       | bool     | `false`    |
| `--max-line-len`     |                          | Max line length when wrapping                                                            | int      | `60`       |
| `-o, --output`       |                          | Output file path (defaults to overwriting input)                                         | string   |            |
| `--shift-time`       |                          | Shift all cue times by the specified duration (e.g. 500ms, -2s, 1s250ms)                 | duration | `0s`       |
| `--skip-backup`      |                          | Do not create a .bak backup when overwriting the input file                              | bool     | `false`    |
| `--skip-words-merge` |                          | Do not merge continuable short lines; only wrap each line independently                  | bool     | `false`    |
| `--strip-hi`         |                          | Remove hearing-impaired cues (e.g. [music])                                              | bool     | `false`    |
| `--strip-hi-mode`    |                          | HI stripping mode: safe, standard, safe-plus, standard-plus                              | string   | `standard` |
| `--strip-style`      |                          | Remove HTML/XML style tags from subtitle text                                            | bool     | `false`    |
| `-w, --workdir`      | `SUBTITLE_TOOLS_WORKDIR` | Working directory base; unique subdirectory per run                                      | string   |            |

Behavior:
- If `-o/--output` is omitted, `fix` overwrites the input file.
- When overwriting the input file, a `*.bak` backup is created by default. Use `--skip-backup` to disable it.
- If `--dry-run` is set, the original file is never modified; output is written to a temporary file.
- If `-w/--workdir` is provided, a unique subdirectory is created inside it per run.
  If omitted, a system temp directory is used and deleted at the end.
- If `--strip-style` is set, all styling (e.g. HTML tags) is removed from subtitle lines.
- By default, `fix` merges continuable short lines and wraps each phrase with balanced line breaks under `--max-line-len`. Use `--skip-words-merge` to wrap each original line independently without merging.
- If `--strip-hi` is set, HI cues are removed after style stripping.
- `--strip-hi-mode safe` is conservative: strips only `[]` cues with low risk of over-cleaning.
- `--strip-hi-mode standard` (default) is more thorough: strips `[]` cues including speaker prefixes and inline cues.
- `--strip-hi-mode safe-plus` strips `[]`, `()`, and `{}` while preserving safe behavior.
- `--strip-hi-mode standard-plus` strips `[]`, `()`, and `{}` with full standard cleanup.
- All HI stripping modes preserve leading dialogue dashes (e.g. `- Thank you.`).
- Music symbols (`♪`, `♫`) are preserved when the line has content (e.g. lyrics), while empty music-only lines are removed.

Examples:

```bash
subtitle-tools fix --strip-hi input.srt
subtitle-tools fix --strip-hi --strip-hi-mode safe input.srt
subtitle-tools fix --strip-hi --strip-hi-mode standard input.srt
subtitle-tools fix --strip-hi --strip-hi-mode safe-plus input.srt
subtitle-tools fix --strip-hi --strip-hi-mode standard-plus input.srt
```

When to use each mode:
- Use `standard` (default) for most files: strips `[]` cues including speaker prefixes.
- Use `safe` when you want minimal intervention and only obvious `[]` cues removed.
- Use `safe-plus` or `standard-plus` when you also want to strip `()` and `{}` cues.
- If unsure, run with `--dry-run` first and inspect the result.

Practical cases:

| Input pattern (example)                        | Recommended mode              | Why                                                                 |
|------------------------------------------------|-------------------------------|---------------------------------------------------------------------|
| `[MUSIC]` on its own line                      | `standard` (default)          | Removes obvious HI-only cues reliably.                              |
| `JOHN: Hello there.`                           | `standard`                    | Speaker prefix is stripped, keeping only the dialogue.              |
| `(whispers) Hello` or `{door closes} Hello`    | `safe-plus`                   | Trims extended HI context while keeping dialogue.                   |
| `JOHN: ♪ (whispers) run! [door slams]`         | `standard-plus`               | Best for heavily cluttered lines when clean dialogue is preferred.  |
| Mixed style + HI: `<i>[MUSIC]</i>`             | `--strip-style` + `standard`  | First removes tags, then strips base HI cues.                       |
| Ambiguous speaker text: `MARIA: We should go.` | `safe` + `--dry-run`          | Avoids over-cleaning when speaker labels may be meaningful.         |

### translate

Translate subtitles to another language using an OpenAI-compatible API

> [!TIP]
> Run `fix` before `translate` to clean the subtitle file. This can improve translation quality and reduce errors from non-standard formatting.
> After translating, you can run `fix` again to apply line wrap to the translated text.

#### Usage:

```text
subtitle-tools translate [flags] <input-file>
```

Flags:

| Flag                         | Environment variable                                | Description                                                              | Type     | Default  |
|------------------------------|-----------------------------------------------------|--------------------------------------------------------------------------|----------|----------|
| `--api-key`                  | `SUBTITLE_TOOLS_TRANSLATE_API_KEY`                  | API key; comma-separated list distributes requests across keys           | string   |          |
| `--dry-run`                  | `SUBTITLE_TOOLS_DRY_RUN`                            | Write output to a temporary file and do not create the final output file | bool     | `false`  |
| `--max-batch-chars`          | `SUBTITLE_TOOLS_TRANSLATE_MAX_BATCH_CHARS`          | Soft limit for the batch payload size                                    | int      | `7000`   |
| `--max-workers`              | `SUBTITLE_TOOLS_TRANSLATE_MAX_WORKERS`              | Number of concurrent translation workers (batches in-flight)             | int      | `2`      |
| `--model`                    | `SUBTITLE_TOOLS_TRANSLATE_MODEL`                    | Model to use (e.g. gpt-5, gemini-flash-latest)                           | string   | required |
| `-o, --output`               |                                                     | Output file path; must not already exist                                 | string   | required |
| `--request-timeout`          | `SUBTITLE_TOOLS_TRANSLATE_REQUEST_TIMEOUT`          | HTTP request timeout duration (e.g. 30s, 1m; 0 disables timeout)         | duration | `2m30s`  |
| `--retry-max-attempts`       | `SUBTITLE_TOOLS_TRANSLATE_RETRY_MAX_ATTEMPTS`       | Max attempts per request for retryable errors                            | int      | `5`      |
| `--retry-parse-max-attempts` | `SUBTITLE_TOOLS_TRANSLATE_RETRY_PARSE_MAX_ATTEMPTS` | Max attempts per batch when model output is invalid/unparseable          | int      | `2`      |
| `--rps`                      | `SUBTITLE_TOOLS_TRANSLATE_RPS`                      | Max requests per second (0 disables rate limiting)                       | float    | `4`      |
| `--source-language`          |                                                     | Source language. If omitted, it’s auto-detected. (e.g. es, es-MX, fr)    | string   |          |
| `--target-language`          |                                                     | Target language (e.g. es, es-MX, fr)                                     | string   | required |
| `--url`                      | `SUBTITLE_TOOLS_TRANSLATE_URL`                      | Base URL for the API endpoint (inferred from --model if omitted)         | string   |          |
| `-w, --workdir`              | `SUBTITLE_TOOLS_WORKDIR`                            | Working directory base; unique subdirectory per run                      | string   |          |

### update

Download and replace the CLI with the latest version.

#### Usage:

```text
subtitle-tools update [flags]
```

Flags:

| Flag            | Environment variable            | Description                                                              | Type   | Default |
|-----------------|---------------------------------|--------------------------------------------------------------------------|--------|---------|
| `--api-key`     | `SUBTITLE_TOOLS_GITHUB_API_KEY` | GitHub API key (optional; helps avoid rate limits)                       | string |         |
| `--dry-run`     | `SUBTITLE_TOOLS_DRY_RUN`        | Download the update but do not replace the current executable            | bool   | `false` |
| `-w, --workdir` | `SUBTITLE_TOOLS_WORKDIR`        | Working directory base; unique subdirectory per run                      | string |         |

## Configuration (environment variables)

You can provide some flag values via environment variables.

Precedence:
1. CLI flag value (if explicitly provided)
2. Environment variable
3. Flag default

> **Bool values accept:** `true/false`, `1/0`, `yes/no`, `on/off`.
