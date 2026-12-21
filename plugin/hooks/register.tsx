// Shows the standing values pellicle keeps, read-only, and lets Claude change them through `pellicle values set`.
import { atom, read, update } from 'claude-code'
import type { EngineInterface, Register } from 'claude-code'

import type { Item } from '../types'

const PANE = 'values'
const values = atom({ plugin: 'pellicle', key: 'values' } as const, null, { shape: 'items-1' })
const cursor = atom({ plugin: 'pellicle', key: 'cursor' } as const, 0)
const note = atom({ plugin: 'pellicle', key: 'note' } as const, '')
const where = atom({ plugin: 'pellicle', key: 'path' } as const, '')
const isOpen = atom({ plugin: 'pellicle', key: 'isOpen' } as const, false)
const lastAnswer = atom({ plugin: 'pellicle', key: 'lastAnswer' } as const, '')

const isItem = (x: unknown): x is Item => {
  const i = x as Item
  return typeof i?.name === 'string' && typeof i.rule === 'string' && Number.isInteger(i.weight)
}

/** An environment variable's value, or empty when unset. */
const env = async ($: EngineInterface, name: string) => {
  try {
    const r = await $.process.run(['printenv', name], { timeoutMs: 5000 })
    return r.exitCode === 0 ? String(r.stdout).trim() : ''
  } catch { return '' }
}

/** Runs pellicle from PATH, else from $GOBIN, else from $HOME/go/bin. Throws when none can be run. */
const pellicle = async ($: EngineInterface, args: string[], stdin?: string) => {
  const init = { timeoutMs: 10000, ...(stdin === undefined ? {} : { stdin }) }
  try { return await $.process.run(['pellicle', ...args], init) } catch (first) {
    const gobin = await env($, 'GOBIN')
    if (gobin) {
      try { return await $.process.run([`${gobin}/pellicle`, ...args], init) } catch { /* try the default next */ }
    }
    const home = await env($, 'HOME')
    if (!home) throw first
    return $.process.run([`${home}/go/bin/pellicle`, ...args], init)
  }
}

/** Reads the list from pellicle, sorted by weight once so rows keep their place while the cursor moves. */
const load = async ($: EngineInterface) => {
  try {
    const r = await pellicle($, ['values', 'list', '--json'])
    if (r.exitCode !== 0) throw new Error(String(r.stderr).trim())
    const got = JSON.parse(String(r.stdout)) as { items?: unknown[]; path?: string }
    if (got.path) await update($, where, () => got.path!)
    const items = (Array.isArray(got.items) ? got.items.filter(isItem) : []).sort((a, b) => b.weight - a.weight)
    await update($, values, () => items)
    await update($, cursor, c => Math.min(c, Math.max(0, items.length - 1)))
    await update($, note, () => '')
  } catch (err) {
    await update($, values, () => [])
    await update($, note, () => `could not run pellicle values list (is pellicle installed, on PATH, in $GOBIN or in ~/go/bin?): ${err instanceof Error ? err.message : String(err)}`)
  }
}

const describe = (x: Item) => `${x.name} (${x.weight}/5)${x.over ? `: wins over ${x.over}` : ''}${x.unless ? `; not when ${x.unless}` : ''}`

const listing = (items: Item[]) => `A person's standing values for their coding assistant. Each says what wins over what, and when it does not hold:\n${items.map((x, i) => `${i + 1}. ${describe(x)}. ${x.rule}`).join('\n')}`

const PROPOSE = {
  type: 'object',
  properties: {
    kind: { type: 'string', enum: ['none', 'edit', 'add'] },
    n: { type: 'integer' }, weight: { type: 'integer' },
    over: { type: 'string' }, unless: { type: 'string' }, name: { type: 'string' }, rule: { type: 'string' },
    line: { type: 'string' },
  },
  required: ['kind', 'n', 'weight', 'over', 'unless', 'name', 'rule', 'line'], additionalProperties: false,
}

/** Checks the typed message against the previous reply and, on a match, saves one proposal file. Never changes the values. */
const propose = async ($: EngineInterface, said: string, model: string) => {
  const items = await read($, values)
  const prior = await read($, lastAnswer)
  if (!items || items.length === 0 || prior === '' || said.trim().length < 4) return
  const r = await $.model.complete({
    model,
    prompt: [
      { text: listing(items), cache: true },
      { text: `The assistant's previous reply:\n<reply>\n${prior.slice(-4000)}\n</reply>\n\nThe person's next message:\n<next>\n${said.slice(0, 3000)}\n</next>\n\nDoes this message object to, or redirect, how the assistant weighed things (wrong emphasis, scope, standard, effort or tradeoff)? Approvals, answers, choices between offered options, questions, bug reports, factual corrections and new requests do not count: kind none.\n\nIf it does, propose the smallest change to the list that would have prevented it, in the person's own words. Either edit one (kind edit, its number n; weight its new firmness 1 to 5 or 0 to leave it; over, what it should win over, or empty to leave it; unless, a condition under which it does not hold, or empty to leave it), or add one (kind add; name 2 to 5 words, rule one sentence, over, unless, weight 1 to 5). line: the change as one short sentence to the person, starting with a verb. Unused fields: empty string or 0.` },
    ],
    schema: PROPOSE,
    effort: 'low',
    maxTokens: 800,
    timeoutMs: 60000,
  })
  if (!r.isAnswered) return
  const got = JSON.parse(r.text) as { kind: string; n: number; name: string; rule: string; line: string }
  if (got.kind === 'none' || got.line.trim() === '') return
  const target = got.kind === 'edit' ? items[got.n - 1] : undefined
  if (got.kind === 'edit' && !target) return
  if (got.kind === 'add' && (got.name.trim() === '' || got.rule.trim() === '')) return
  const path = await read($, where)
  if (path === '') return
  const dir = path.replace(/[^/]+$/, 'proposals')
  const at = new Date().toISOString()
  const file = `${dir}/${at.replace(/[:.]/g, '-')}-${Math.random().toString(36).slice(2, 8)}.json`
  // umask 077 makes the directory 0700 and the file 0600: it holds typed messages.
  await $.process.run(['sh', '-c', 'umask 077 && mkdir -p "$1" && cat > "$2"', 'pellicle', dir, file], {
    timeoutMs: 5000,
    stdin: `${JSON.stringify({ at, said: said.slice(0, 3000), reply: prior.slice(-1500), proposal: got, target: target?.name ?? null }, null, 1)}\n`,
  })
}

/** Proposals saved by v0.1.0 were not private: makes an existing proposals directory 0700 and its files 0600. */
const tightenProposals = async ($: EngineInterface) => {
  const path = await read($, where)
  if (path === '') return
  const dir = path.replace(/[^/]+$/, 'proposals')
  try {
    await $.process.run(['sh', '-c', '[ -d "$1" ] || exit 0; chmod 700 "$1" && find "$1" -type f -exec chmod 600 {} +', 'pellicle', dir], { timeoutMs: 5000 })
  } catch { /* the next start tries again */ }
}

const TOOL = {
  name: 'set',
  title: 'Standing values',
  description: `Change the person's standing values: the list shown in their Values pane and given to you at session start, each saying what wins over what and when it does not hold, with a firmness from 1 to 5. Use it whenever they say, in any words, that one should hold more or less firmly, that it does or doesn't apply somewhere, what it should win over, or to add, rename or drop one. Put conditions in \`unless\` and the losing side in \`over\`, in their words; call it with no fields to read the list when unsure of a name. "More" or "less" is one step. Names must match the list; names it cannot find come back as no_such_value. After a change, tell them in one line what now reads differently.`,
  inputSchema: {
    type: 'object',
    additionalProperties: false,
    properties: {
      changes: { type: 'array', items: { type: 'object', additionalProperties: false, required: ['name', 'weight'], properties: { name: { type: 'string' }, weight: { type: 'integer', minimum: 1, maximum: 5 } } } },
      add: {
        type: 'object', additionalProperties: false, required: ['name', 'rule', 'weight'],
        properties: {
          name: { type: 'string', description: '2 to 5 words' },
          rule: { type: 'string', description: 'one sentence: what matters, in the person\'s terms' },
          over: { type: 'string', description: 'what it wins over' },
          unless: { type: 'string', description: 'when it does not hold' },
          weight: { type: 'integer', minimum: 1, maximum: 5 },
        },
      },
      edit: {
        type: 'array',
        items: {
          type: 'object', additionalProperties: false, required: ['name'],
          properties: {
            name: { type: 'string', description: 'the current name' },
            rename: { type: 'string' },
            rule: { type: 'string' },
            over: { type: 'string', description: 'what it wins over; empty string clears it' },
            unless: { type: 'string', description: 'when it does not hold; empty string clears it' },
          },
        },
      },
      remove: { type: 'array', items: { type: 'string' }, description: 'names to drop' },
    },
  },
}

export const register: Register = (on, options) => {
  const isCapturing = options.captureCorrections === true
  const model = typeof options.proposalModel === 'string' && options.proposalModel.trim() !== '' ? options.proposalModel.trim() : 'claude-sonnet-5-6'
  let isPerson = false
  on('session.start', async ($, e, next) => {
    await $.command.register({ name: 'values', description: 'Show your standing values beside the chat' })
    await $.tool.register({ ...TOOL, isDeferred: false })
    isPerson = isCapturing && e.isInteractive === true
    await load($)
    if (isCapturing) await tightenProposals($)
    return next(e)
  })

  on('command.run', { command: 'values' }, async $ => {
    await load($)
    await $.ui.open({ id: PANE, title: 'Values' })
    return { text: 'Values pane open. Ask Claude to change one, or ctrl+x tab into the pane.' }
  })

  on('tool.run', { tool: 'mcp__pellicle__set' }, async ($, e) => {
    const done: string[] = []
    let missed: string[] = []
    const { changes, add, edit, remove } = e
    if (changes || add || edit || remove) {
      try {
        const r = await pellicle($, ['values', 'set'], JSON.stringify({ changes, add, edit, remove }))
        if (r.exitCode !== 0) return { result: JSON.stringify({ error: String(r.stderr).trim() || 'pellicle values set failed', done: [] }) }
        const got = JSON.parse(String(r.stdout)) as { done?: string[]; no_such_value?: string[] }
        done.push(...(got.done ?? []))
        missed = got.no_such_value ?? []
      } catch (err) {
        return { result: JSON.stringify({ error: `could not run pellicle values set: ${err instanceof Error ? err.message : String(err)}`, done: [] }) }
      }
    }
    await load($)
    const items = (await read($, values)) ?? []
    return { result: JSON.stringify({ done, ...(missed.length ? { no_such_value: missed } : {}), values: items.map(describe) }) }
  })

  if (isCapturing) {
    on('turn.complete', async ($, e, next) => {
      const done = await next(e)
      if (e.agentId === undefined && e.reason === 'answer') await update($, lastAnswer, () => e.answer)
      return done
    })
    on('prompt.submit', async ($, e, next) => {
      if (isPerson && !e.command && !e.isMeta) void propose($, e.text, model).catch(err => update($, note, () => `could not read your message: ${err instanceof Error ? err.message : String(err)}`))
      return next(e)
    })
  }

  on('ui.render', { component: 'Pane', requestId: PANE }, async ($, e) => {
    const { Box, Text, Button } = $.ui.resolve(e)
    const items = await read($, values)
    const said = await read($, note)
    if (items === null || items.length === 0) return <Text dimColor wrap="wrap">{said || 'No values yet. Add one by asking Claude, or see pellicle values set.'}</Text>
    const at = Math.min(await read($, cursor), items.length - 1)
    const open = await read($, isOpen)
    const path = await read($, where)
    const nameW = Math.max(14, Math.min(28, Math.floor(e.props.bodyColumns * 0.3)))
    return (
      <Box flexDirection="column">
        <Box><Text dimColor wrap="truncate-end">{' firm  '}{'value'.padEnd(nameW)}{'  wins over'}</Text></Box>
        {items.map((x, i) => {
          const sel = i === at
          const name = x.name.length > nameW ? `${x.name.slice(0, nameW - 3)}...` : x.name
          return (
            <Box key={`row-${i}`} flexDirection="column">
              <Text wrap="truncate-end">
                <Text color={sel ? 'claude' : undefined}>{sel ? '>' : ' '}</Text>
                <Text bold={sel}>{`  ${x.weight}  `}</Text>
                <Text bold={sel}>{name.padEnd(nameW)}</Text>
                <Text dimColor>{`  ${x.over ?? ''}`}</Text>
              </Text>
              {sel && open ? (
                <Box marginLeft={4} flexDirection="column">
                  {x.unless ? <Text wrap="wrap">not when {x.unless}</Text> : null}
                  <Text dimColor wrap="wrap">{x.rule}</Text>
                </Box>
              ) : null}
            </Box>
          )
        })}
        <Box marginTop={1} columnGap={2} flexWrap="wrap">
          <Button key="up" plain hotkey="k" label="up" onPress={() => update($, cursor, c => Math.max(0, Math.min(c, items.length - 1) - 1))} />
          <Button key="down" plain hotkey="j" label="down" onPress={() => update($, cursor, c => Math.min(items.length - 1, c + 1))} />
          <Button key="info" plain hotkey="i" label={open ? 'less' : 'detail'} onPress={() => update($, isOpen, o => !o)} />
        </Box>
        {said ? <Text color="warning" wrap="wrap">{said}</Text> : null}
        {path ? <Text dimColor wrap="truncate-start">{path}</Text> : null}
      </Box>
    )
  })
}
