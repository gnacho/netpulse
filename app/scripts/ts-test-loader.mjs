// Node test loader: resolves extensionless relative imports to their .ts
// files. The app sources use bundler resolution (Vite), but Node's native
// type stripping requires an explicit extension. Registered once via
// `node --import ./scripts/ts-test-loader.mjs --test ...`.
import { registerHooks } from 'node:module'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { dirname, resolve as resolvePath } from 'node:path'

// `@/` is Vite's alias for `app/src`. Without it a test can only reach the
// hand-written fixtures next to it, never the real demo canon, which is how
// the demo ended up unable to exercise its own site tunnel (#2472).
const SRC = resolvePath(dirname(fileURLToPath(import.meta.url)), '..', 'src')

registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier.startsWith('@/')) {
      const url = pathToFileURL(resolvePath(SRC, specifier.slice(2))).href
      // Node needs the import attribute for JSON; the bundler infers it from
      // the extension, so the sources do not carry one.
      if (specifier.endsWith('.json')) {
        return { url, importAttributes: { type: 'json' }, shortCircuit: true }
      }
      try {
        return nextResolve(url, context)
      } catch {
        return nextResolve(url + '.ts', context)
      }
    }
    if (
      (specifier.startsWith('./') || specifier.startsWith('../')) &&
      !/\.[a-z0-9]+$/i.test(specifier)
    ) {
      try {
        return nextResolve(specifier + '.ts', context)
      } catch {
        /* fall through to the default resolution */
      }
    }
    return nextResolve(specifier, context)
  },
})
