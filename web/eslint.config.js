import js from '@eslint/js'
import globals from 'globals'
import jsxA11y from 'eslint-plugin-jsx-a11y'
import reactHooks from 'eslint-plugin-react-hooks'
import reactRefresh from 'eslint-plugin-react-refresh'
import tseslint from 'typescript-eslint'

export default tseslint.config(
  {
    ignores: ['node_modules', 'storybook-static', 'test-results', 'playwright-report', 'src/api/schema.d.ts'],
  },
  {
    files: ['**/*.{ts,tsx}'],
    extends: [js.configs.recommended, ...tseslint.configs.recommended, jsxA11y.flatConfigs.strict],
    languageOptions: { ecmaVersion: 2023, globals: globals.browser },
    plugins: { 'react-hooks': reactHooks, 'react-refresh': reactRefresh },
    rules: {
      ...reactHooks.configs.recommended.rules,
      'react-refresh/only-export-components': ['warn', { allowConstantExport: true }],
      '@typescript-eslint/no-unused-vars': ['error', { argsIgnorePattern: '^_', varsIgnorePattern: '^_' }],
      // Scrollable regions must be keyboard-reachable (axe scrollable-region-focusable).
      'jsx-a11y/no-noninteractive-tabindex': ['error', { roles: ['tabpanel', 'region'] }],
      // Design rule: UI uses tokens, never raw colours.
      'no-restricted-syntax': [
        'error',
        {
          selector: 'Literal[value=/#[0-9a-fA-F]{3,8}\b/]',
          message: 'Use design tokens (Tailwind theme or var(--token)), not raw hex colours.',
        },
      ],
    },
  },
  {
    files: ['**/*.stories.tsx', '**/*.test.tsx', 'e2e/**'],
    rules: { 'react-refresh/only-export-components': 'off' },
  },
  {
    // The browser specs open ⌘K with openPalette (e2e/helpers.ts): right
    // after a navigation the shell may not be listening for the shortcut
    // yet, and a single press is then lost (phase9 raced on it).
    files: ['e2e/**'],
    ignores: ['e2e/helpers.ts'],
    rules: {
      'no-restricted-syntax': [
        'error',
        {
          selector: 'Literal[value=/#[0-9a-fA-F]{3,8}\b/]',
          message: 'Use design tokens (Tailwind theme or var(--token)), not raw hex colours.',
        },
        {
          selector:
            "CallExpression[callee.property.name='press'] > Literal[value=/^(Control|Meta|ControlOrMeta)\\+k$/i]",
          message:
            'Open the palette with openPalette (e2e/helpers.ts): a single press right after a navigation can be lost.',
        },
      ],
    },
  },
)
