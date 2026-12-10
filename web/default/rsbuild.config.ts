import path from 'node:path'
import { fileURLToPath } from 'node:url'

import { defineConfig, loadEnv, rspack } from '@rsbuild/core'
import { pluginReact } from '@rsbuild/plugin-react'
import { pluginTailwindcss } from '@rsbuild/plugin-tailwindcss'
import { tanstackRouter } from '@tanstack/router-plugin/rspack'

const __dirname = path.dirname(fileURLToPath(import.meta.url))

/**
 * 许可证文件必须随前端发布产物一同分发（见根目录 NOTICE）。
 * 构建时从仓库根目录复制到 dist/licenses/，因此也会被后端
 * `//go:embed web/default/dist` 打进独立二进制。
 */
const LICENSE_COPY_PATTERNS = [
  {
    from: path.resolve(__dirname, '../../LICENSE'),
    to: 'licenses/LICENSE',
    toType: 'file' as const,
  },
  {
    from: path.resolve(__dirname, '../../NOTICE'),
    to: 'licenses/NOTICE',
    toType: 'file' as const,
  },
  {
    from: path.resolve(__dirname, '../../THIRD-PARTY-LICENSES.md'),
    to: 'licenses/THIRD-PARTY-LICENSES.md',
    toType: 'file' as const,
  },
]

export default defineConfig(({ envMode }) => {
  const env = loadEnv({ mode: envMode, prefixes: ['VITE_'] })
  const serverUrl =
    process.env.VITE_REACT_APP_SERVER_URL ||
    env.rawPublicVars.VITE_REACT_APP_SERVER_URL ||
    'http://localhost:3000'

  const isProd = envMode === 'production'
  const devProxy = Object.fromEntries(
    (['/api', '/mj', '/pg'] as const).map((key) => [
      key,
      { target: serverUrl, changeOrigin: true },
    ])
  ) as Record<string, { target: string; changeOrigin: boolean }>

  return {
    plugins: [pluginReact(), pluginTailwindcss({ optimize: false })],
    // Rsbuild 2: replaces deprecated `performance.chunkSplit` (RSPack 2 aligned)
    splitChunks: {
      preset: 'default',
      cacheGroups: {
        'vendor-react': {
          test: /node_modules[\\/](react|react-dom)[\\/]/,
          name: 'vendor-react',
          chunks: 'all',
          priority: 0,
          enforce: true,
        },
        'vendor-ui-primitives': {
          test: /node_modules[\\/](@base-ui|@radix-ui)[\\/]/,
          name: 'vendor-ui-primitives',
          chunks: 'all',
          priority: 0,
          enforce: true,
        },
        'vendor-tanstack': {
          test: /node_modules[\\/]@tanstack[\\/]/,
          name: 'vendor-tanstack',
          chunks: 'all',
          priority: 0,
          enforce: true,
        },
      },
    },
    source: {
      entry: {
        index: './src/main.tsx',
      },
    },
    resolve: {
      alias: {
        '@': path.resolve(__dirname, './src'),
      },
    },
    html: {
      template: './index.html',
    },
    server: {
      host: '0.0.0.0',
      port: 8000,
      strictPort: true,
      proxy: devProxy,
    },
    output: {
      // Production optimizations
      minify: isProd,
      target: 'web',
      distPath: {
        root: 'dist',
      },
      // Remove stale hashed chunks from previous builds before emitting.
      // Leftover old chunks can be embedded/served alongside the new index.html and
      // crash old SPA sessions that lazy-load a mixed old/new module graph.
      //
      // Production builds only: `dist/` is also the source of the backend's
      // `//go:embed web/default/dist`. Dev serves from memory and never emits here,
      // but cleaning it anyway empties the directory and breaks `go run main.go`
      // ("cannot embed directory ... contains no embeddable files"), which leaves
      // the dev proxy without a backend and every /api call failing with 5xx.
      cleanDistPath: isProd,
      // Rely on Rsbuild default legalComments ("linked" → per-chunk *.LICENSE.txt) in all modes.
      // Do not set "none" in production: that strips minifier-preserved third-party notices and
      // extracted license files, which some distributions require for open-source compliance.
    },
    performance: {
      // Remove console in production
      removeConsole: isProd ? ['log'] : false,
      buildCache: false,
    },
    tools: {
      rspack: {
        plugins: [
          new rspack.CopyRspackPlugin({
            patterns: LICENSE_COPY_PATTERNS,
          }),
          tanstackRouter({
            target: 'react',
            // Dev: avoid per-route async chunks (reduces white flash on navigation + faster HMR feedback).
            // Prod: keep route-based code splitting.
            autoCodeSplitting: isProd,
          }),
        ],
      },
    },
  }
})
