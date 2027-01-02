# The pictures of the guides

The guides in `resources/content/<language>/docs` show two kinds of pictures,
both kept in `resources/site` and served at `/assets/site/<name>`:

| Picture | Files | Made by |
| --- | --- | --- |
| The layers of Luna | `architecture.<language>.svg`, `architecture.<language>.dark.svg` | `architecture.mjs` from `architecture.json` |
| Screenshots of the dashboard | `shot-<name>.<language>.webp`, `shot-<name>.<language>.dark.webp` | `screenshots.mjs` (started by `run.sh`) |

Every picture exists for every language and for both themes. A guide names
the light one, `![Caption](/assets/site/shot-files.en.webp)`, on a line of
its own; the page adds the dark twin (`.dark` before the extension) and
shows the one of the reader's theme. `tests/site_test.go` fails when a
guide names a picture that is missing in either theme.

## Everything in one run

```
cd scripts/docs
npm install              # once: playwright-core
npm run all              # the diagram, then the screenshots
```

`npm run architecture` needs only Node. `npm run screenshots` (`run.sh`)
builds luna-dashboard, luna-pages, luna-files, luna-forms, luna-scripts and
luna-vault from the folders next to this one, starts them on empty
databases `*_docs`, fills a sample project and takes every screenshot in
every language and theme (about a minute and a half for three languages).
It needs Go, Google Chrome (`CHROME=/path/to/chrome` for another one) and a
PostgreSQL where it may create databases:

```
PG=postgres://postgres@127.0.0.1:5432 npm run screenshots
npm run screenshots -- pl        # one language only
```

It is a bash script: Linux, macOS, WSL or Git Bash.

## A new language

1. The guides: `resources/content/<language>/docs`, and the dashboard's own
   words in `app/locale`.
2. The diagram: a block for the language in `architecture.json` (the same
   layers and boxes as `en`), then `npm run architecture`.
3. The screenshots: nothing to write; `npm run screenshots` takes the
   languages from `resources/content`.
4. In the new guides, name the pictures with the language's code
   (`shot-files.pl.webp`).

## A new picture

One more `shot('shot-<name>', '<path in the dashboard>')` line in
`screenshots.mjs` (and the sample data it needs above it), then its name in
the guides of every language.
