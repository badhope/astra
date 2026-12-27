import type { KnipConfig } from 'knip'

const config: KnipConfig = {
  entry: ['src/main.tsx', 'public/sw.js'],
  ignore: ['src/components/ui/**'],
}

export default config
