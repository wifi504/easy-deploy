import type * as Monaco from 'monaco-editor'
import type { IRawGrammar } from 'vscode-textmate'
import { loadWASM, OnigScanner, OnigString } from 'vscode-oniguruma'
import onigurumaURL from 'vscode-oniguruma/release/onig.wasm?url'
import { Registry } from 'vscode-textmate'
import { grammars, sourceLanguages } from '@/utils/sourceLanguages'

let registry: Registry | undefined
const tokenScopes: Record<string, string> = {
  'constant.character': 'string.escape',
  'constant.language': 'keyword',
  'constant.numeric': 'number',
  'entity.name.tag': 'tag',
  'entity.other.attribute-name': 'attribute.name',
  'punctuation.definition.tag': 'delimiter.html',
  'storage.modifier': 'keyword',
  'storage.type': 'keyword',
  'support.constant.property-value': 'attribute.value',
  'support.type.property-name': 'attribute.name',
}

function monacoToken(scopes: string[]) {
  for (let index = scopes.length - 1; index >= 0; index--) {
    const scope = scopes[index]!
    const match = Object.keys(tokenScopes).find(prefix => scope === prefix || scope.startsWith(`${prefix}.`))
    if (match)
      return tokenScopes[match]!
    if (/^(?:comment|string|keyword|invalid|markup)(?:\.|$)/.test(scope))
      return scope
  }
  return scopes.at(-1) ?? ''
}

export function registerAdditionalLanguages(monaco: typeof Monaco) {
  const registered = new Set(monaco.languages.getLanguages().map(language => language.id))
  for (const { id, name, tmScope } of sourceLanguages) {
    if (registered.has(id))
      continue
    registered.add(id)
    monaco.languages.register({
      id,
      aliases: [name],
    })
    monaco.languages.onLanguage(id, () => {
      void installTokenizer(monaco, id, tmScope).catch((error) => {
        console.warn('无法加载语法高亮', id, error)
      })
    })
  }
}

async function installTokenizer(monaco: typeof Monaco, id: string, scope: string) {
  const definition = await grammars.get(scope)?.()
  if (!definition)
    return

  registry ??= new Registry({
    onigLib: fetch(onigurumaURL).then(async response => loadWASM(await response.arrayBuffer())).then(() => ({
      createOnigScanner: patterns => new OnigScanner(patterns),
      createOnigString: text => new OnigString(text),
    })),
    async loadGrammar(scopeName) {
      const grammar = await grammars.get(scopeName)?.()
      return grammar
        ? { ...grammar, scopeName } as unknown as IRawGrammar
        : null
    },
  })
  const grammar = await registry.loadGrammar(definition.scopeName)
  if (!grammar)
    return
  type Stack = ReturnType<typeof grammar.tokenizeLine>['ruleStack']

  class State implements Monaco.languages.IState {
    constructor(readonly stack: Stack | null) {}

    clone() {
      return this
    }

    equals(other: Monaco.languages.IState) {
      return other instanceof State && (this.stack === other.stack || (other.stack !== null && this.stack?.equals(other.stack) === true))
    }
  }

  monaco.languages.setTokensProvider(id, {
    getInitialState: () => new State(null),
    tokenize(line, state: State) {
      if (line.length > 20_000) {
        return {
          endState: state,
          tokens: [
            { startIndex: 0, scopes: '' },
          ],
        }
      }

      const result = grammar.tokenizeLine(line, state.stack, 50)
      if (result.stoppedEarly) {
        return {
          endState: state,
          tokens: [
            { startIndex: 0, scopes: '' },
          ],
        }
      }

      return {
        endState: new State(result.ruleStack),
        tokens: result.tokens.map(token => ({
          startIndex: token.startIndex,
          scopes: monacoToken(token.scopes),
        })),
      }
    },
  })
}
