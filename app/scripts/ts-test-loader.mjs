// Node test loader: resolves extensionless relative imports to their .ts
// files. The app sources use bundler resolution (Vite), but Node's native
// type stripping requires an explicit extension. Registered once via
// `node --import ./scripts/ts-test-loader.mjs --test ...`.
import { registerHooks } from 'node:module'

registerHooks({
  resolve(specifier, context, nextResolve) {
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
