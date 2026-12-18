import antfu from '@antfu/eslint-config'

export default antfu({
  vue: true,
  javascript: true,
  typescript: true,
  markdown: true,
  ignores: ['dist/**'],
  rules: {
    'no-console': 'off',
    'vue/block-order': [
      'error',
      {
        order: ['template', 'script', 'style'],
      },
    ],
    'no-cond-assign': ['error', 'except-parens'],
    'vue/component-name-in-template-casing': [
      'error',
      'kebab-case',
      { registeredComponentsOnly: false },
    ],
    'ts/no-explicit-any': 'off',
    'antfu/if-newline': 'off',
    'eslint-comments/no-unlimited-disable': 'off',
  },
})
