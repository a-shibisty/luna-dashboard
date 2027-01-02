# The script editor's bundle

`luna-scripting.js` is the script editor of the Scripting section: blueprintsjs (`@blueprintsjs/core`, `editor`, `flow`) and the page's logic in one file, `window.LunaScripting`. Its source and build are in **luna-scripts/editor**:

```bash
cd luna-scripts/editor
npm install && npm run build          # or: node build.mjs /path/to/blueprintsjs (a checkout of the monorepo)
cp dist/luna-scripting.js dist/manifest.json ../../luna-dashboard/resources/scripting/
```

`manifest.json` says what the file was built from and its sha256. The dashboard checks the hash at start and in its tests: a file that differs from the manifest is an error, so copy both. The file is served at `/assets/scripting/luna-scripting.js?v=<hash>`, cached for a year.
