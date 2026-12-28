# Vendored test dependencies

## axe-core 4.14.1

- Source: npm package `axe-core@4.14.1` (`https://registry.npmjs.org/axe-core/-/axe-core-4.14.1.tgz`)
- Files: `axe.min.js` (unmodified), `LICENSE` (Mozilla Public License 2.0)
- License: MPL-2.0, https://www.mozilla.org/MPL/2.0/

`axe.min.js` is loaded directly into Playwright pages by `test/browser/a11y.py` so accessibility checks never fetch code from a CDN at test time. To update, extract `package/axe.min.js` and `package/LICENSE` from a newer pinned tarball and update this note.
