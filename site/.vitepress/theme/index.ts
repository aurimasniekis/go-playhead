// Adapted from the sibling project go-orbit's site (Apache-2.0, same author).
import DefaultTheme from 'vitepress/theme';
import type { Theme } from 'vitepress';

// The fonts of the PlayHead web UI (web/src/styles), self-hosted.
import '@fontsource-variable/inter';
import '@fontsource-variable/jetbrains-mono';

import Shot from './Shot.vue';
import './custom.css';

export default {
  extends: DefaultTheme,
  enhanceApp({ app }) {
    app.component('Shot', Shot);
  },
} satisfies Theme;
