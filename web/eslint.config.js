import js from '@eslint/js'
import reactHooks from 'eslint-plugin-react-hooks'
import globals from 'globals'
import tseslint from 'typescript-eslint'

export default tseslint.config(
  { ignores: ['dist', 'src/api/schema.d.ts', 'playwright-report', 'test-results'] },
  {
    files: ['**/*.{ts,tsx}'],
    extends: [js.configs.recommended, ...tseslint.configs.recommended],
    languageOptions: { globals: { ...globals.browser, ...globals.node } },
    plugins: { 'react-hooks': reactHooks },
    rules: {
      ...reactHooks.configs.recommended.rules,
      // La sesión vive en memoria: nada de almacenamiento del navegador.
      'no-restricted-globals': ['error', 'localStorage', 'sessionStorage', 'indexedDB'],
      // Todo pasa por el cliente de la API (cabeceras, renovación del token).
      'no-restricted-syntax': ['error', { selector: "CallExpression[callee.name='fetch']", message: 'Usa api (src/api/client.ts)' }],
    },
  },
  {
    files: ['src/api/client.ts', 'src/api/session.ts', 'src/api/transport.ts', 'e2e/**', '**/*.test.ts'],
    rules: { 'no-restricted-syntax': 'off' },
  },
)
