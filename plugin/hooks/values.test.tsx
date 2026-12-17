import { expect, test } from 'claude-code/testing'
import type { TestBody } from 'claude-code/testing'

type Args = Parameters<TestBody>

const PANE = { plugin: 'pellicle', component: 'Pane', requestId: 'values', surface: 'terminal',
  props: { title: 'Values', isFocused: true, bodyColumns: 70, placement: 'dock', scroll: { offset: 0, bodyRows: 30 }, view: {} } } as const
const LIST = [
  { name: 'Alpha first', weight: 5, rule: 'Do alpha before beta.', over: 'beta', unless: 'beta is urgent' },
  { name: 'Beta second', weight: 3, rule: 'Do beta after alpha.' },
]

type Run = { argv: readonly string[]; init?: { stdin?: string } }
type It = { name: string; weight: number; rule: string; over?: string; unless?: string }
type Change = { changes?: { name: string; weight: number }[]; add?: It; edit?: (Partial<It> & { name: string })[]; remove?: string[] }

/** Stands in for the pellicle CLI: list --json and set, both by name, over a file held in `disk`. */
const fakePellicle = (start: It[]) => {
  const pel = { disk: JSON.stringify({ version: 1, items: start }), sets: 0, calls: [] as string[][], isMissing: false, run: (_: unknown, e: Run) => {
    const ok = (stdout: string, exitCode = 0, stderr = '') => ({ value: { exitCode, stdout, stderr, isStdoutTruncated: false, isStderrTruncated: false } })
    if (!e.argv[0]!.endsWith('pellicle')) {
      if (e.argv[0] === 'printenv') return ok('/home/x')
      return ok('')
    }
    if (pel.isMissing) throw new Error('not found')
    pel.calls.push([...e.argv])
    const d = JSON.parse(pel.disk) as { items: It[] }
    const items = d.items
    if (e.argv[2] === 'list') return ok(JSON.stringify({ version: 1, path: '/data/pellicle/values.json', items }))
    const c = JSON.parse(e.init?.stdin ?? '{}') as Change
    const done: string[] = [], missed: string[] = []
    const find = (n: string) => items.findIndex(x => x.name.toLowerCase() === n.toLowerCase())
    for (const w of c.changes ?? []) { const i = find(w.name); if (i < 0) missed.push(w.name); else { items[i] = { ...items[i]!, weight: w.weight }; done.push(`${items[i]!.name}: now ${w.weight}/5`) } }
    for (const x of c.edit ?? []) { const i = find(x.name); if (i < 0) missed.push(x.name); else { items[i] = { ...items[i]!, ...x, name: x.name }; done.push(`edited ${x.name}`) } }
    for (const n of c.remove ?? []) { const i = find(n); if (i < 0) missed.push(n); else { items.splice(i, 1); done.push(`removed ${n}`) } }
    if (c.add) { items.push(c.add); done.push(`added ${c.add.name}`) }
    if (done.length) { pel.disk = JSON.stringify({ version: 1, items }); pel.sets++ }
    return ok(JSON.stringify({ done, no_such_value: missed, items }))
  } }
  return pel
}

const wait = (ms: number) => new Promise<void>(r => (globalThis as unknown as { setTimeout: (f: () => void, ms: number) => void }).setTimeout(r, ms))

test('the pane lists the values and never writes', async ($, on) => {
  let written = ''
  on('command.register', () => ({ value: { command: 'values' } }))
  on('tool.register', () => ({ value: undefined as never }))
  const pel = fakePellicle(LIST)
  on('process.run', pel.run as never)
  on('fs.write', (_, e) => { written = e.text; return { value: undefined } })
  on('session.start', (_, e) => ({ cwd: e.cwd }))
  await $.session.start({ cwd: '/', surface: 'terminal', isInteractive: true })
  const ui = await $.ui.mount(PANE)
  expect(await ui.find({ type: 'Text', text: /Alpha first/ })).toBeTruthy()
  expect(await ui.find({ type: 'Text', text: /Beta second/ })).toBeTruthy()
  await ui.press({ key: 'down' })
  await ui.press({ key: 'info' })
  expect(await ui.find({ type: 'Text', text: /Do beta after alpha/ })).toBeTruthy()
  expect(written).toBe('')
  expect(pel.sets).toBe(0)
  expect(pel.calls.every(c => c[1] === 'values' && c[2] === 'list')).toBe(true)
  await ui.unmount()
})

test('the pane says so when pellicle cannot be run', async ($, on) => {
  on('command.register', () => ({ value: { command: 'values' } }))
  on('tool.register', () => ({ value: undefined as never }))
  const pel = fakePellicle(LIST)
  pel.isMissing = true
  on('process.run', pel.run as never)
  on('session.start', (_, e) => ({ cwd: e.cwd }))
  await $.session.start({ cwd: '/', surface: 'terminal', isInteractive: true })
  const ui = await $.ui.mount(PANE)
  expect(await ui.find({ type: 'Text', text: /could not run pellicle/ })).toBeTruthy()
  await ui.unmount()
})

test('the tool changes values through pellicle values set and reports missing names', async ($, on) => {
  on('command.register', () => ({ value: { command: 'values' } }))
  on('tool.register', () => ({ value: undefined as never }))
  const pel = fakePellicle(LIST)
  on('process.run', pel.run as never)
  on('session.start', (_, e) => ({ cwd: e.cwd }))
  await $.session.start({ cwd: '/', surface: 'terminal', isInteractive: true })
  const r = JSON.stringify(await $.tool.run({ tool: 'mcp__pellicle__set', changes: [{ name: 'beta second', weight: 1 }, { name: 'nope', weight: 2 }] } as never))
  expect(r).toContain('no_such_value')
  expect(r).toContain('nope')
  expect(r).toContain('Beta second: now 1/5')
  expect(pel.calls.some(c => c[2] === 'set')).toBe(true)
  expect((JSON.parse(pel.disk) as { items: It[] }).items[1]!.weight).toBe(1)
})

test('a list changed on disk after start is what the tool and the pane see', async ($, on) => {
  on('command.register', () => ({ value: { command: 'values' } }))
  on('tool.register', () => ({ value: undefined as never }))
  on('ui.open', () => ({ value: { isPlaced: true } as never }))
  const pel = fakePellicle(LIST)
  on('process.run', pel.run as never)
  on('session.start', (_, e) => ({ cwd: e.cwd }))
  await $.session.start({ cwd: '/', surface: 'terminal', isInteractive: true })
  pel.disk = JSON.stringify({ version: 1, items: [{ name: 'Rebuilt elsewhere', weight: 4, rule: 'Changed outside.' }, { name: 'Beta second', weight: 3, rule: 'Do beta after alpha.' }] })
  await $.command.run({ command: 'values' } as never)
  const ui = await $.ui.mount(PANE)
  expect(await ui.find({ type: 'Text', text: /Rebuilt elsewhere/ })).toBeTruthy()
  expect(await ui.find({ type: 'Text', text: /Alpha first/ })).toBeFalsy()
  await ui.unmount()
  pel.disk = JSON.stringify({ version: 1, items: [{ name: 'Beta second', weight: 3, rule: 'Do beta after alpha.' }] })
  const r = JSON.stringify(await $.tool.run({ tool: 'mcp__pellicle__set', remove: ['Rebuilt elsewhere'] } as never))
  expect(r).toContain('no_such_value')
  expect(r).toContain('Beta second (3/5)')
})

const captureBody = async ($: Args[0], on: Args[1], isOn: boolean) => {
  const writes: Record<string, string> = {}
  const models: string[] = []
  let asked = 0
  on('command.register', () => ({ value: { command: 'values' } }))
  on('tool.register', () => ({ value: undefined as never }))
  const pel = fakePellicle(LIST)
  // The proposal is written by a umask-077 shell, so the file is 0600 and its directory 0700.
  on('process.run', ((h: unknown, e: Run & { argv: string[] }) => {
    if (e.argv[0] === 'sh' && !e.argv[2]!.includes('chmod')) {
      expect(e.argv[2]).toContain('umask 077')
      writes[e.argv[5]!] = e.init?.stdin ?? ''
      return { value: { exitCode: 0, stdout: '', stderr: '', isStdoutTruncated: false, isStderrTruncated: false } }
    }
    return pel.run(h, e)
  }) as never)
  on('fs.write', () => { throw new Error('proposals must not be written with fs.write') })
  on('model.complete', (_, e) => (models.push((e as { model?: string }).model ?? ''), asked++, { value: { isAnswered: true, text: JSON.stringify({ kind: 'edit', n: 1, weight: 0, over: '', unless: 'it is a draft', name: '', rule: '', line: 'Add a condition to Alpha first.' }), usage: { inputTokens: 1, outputTokens: 1 } } as never }))
  on('session.start', (_, e) => ({ cwd: e.cwd }))
  on('turn.complete', (_, e) => ({ text: e.answer }))
  on('prompt.submit', (_, e) => ({ text: e.text }))
  await $.session.start({ cwd: '/', surface: 'terminal', isInteractive: true })
  await $.turn.complete({ answer: 'I did beta first.', reason: 'answer', durationMs: 1, isAborted: false, turnId: 't1' })
  await $.prompt.submit({ text: 'no, always do alpha first' } as never)
  for (let i = 0; i < (isOn ? 200 : 10) && Object.keys(writes).length === 0; i++) await wait(5)
  return { writes, asked, pel, models }
}

test('capture is off by default: nothing is sent to a model or written', async ($, on) => {
  const { writes, asked, pel } = await captureBody($, on, false)
  expect(asked).toBe(0)
  expect(Object.keys(writes)).toEqual([])
  expect(pel.sets).toBe(0)
})

test('with capture on, a correction is saved only as a proposal beside the values file', { options: { captureCorrections: true } }, async ($, on) => {
  const { writes, asked, pel, models } = await captureBody($, on, true)
  expect(asked).toBe(1)
  const paths = Object.keys(writes)
  expect(paths.length).toBe(1)
  expect(paths[0]!.startsWith('/data/pellicle/proposals/')).toBe(true)
  expect(writes[paths[0]!]).toContain('it is a draft')
  expect(pel.sets).toBe(0)
  expect(models).toEqual(['claude-sonnet-5-5'])
})

test('the model for checking corrections is an option', { options: { captureCorrections: true, proposalModel: 'claude-haiku-5' } }, async ($, on) => {
  const { models } = await captureBody($, on, true)
  expect(models).toEqual(['claude-haiku-5'])
})

test('pellicle is found in GOBIN when it is not on PATH', async ($, on) => {
  const calls: string[] = []
  on('command.register', () => ({ value: { command: 'values' } }))
  on('tool.register', () => ({ value: undefined as never }))
  on('process.run', ((_: unknown, e: Run) => {
    const ok = (stdout: string, exitCode = 0) => ({ value: { exitCode, stdout, stderr: '', isStdoutTruncated: false, isStderrTruncated: false } })
    calls.push(e.argv[0]!)
    if (e.argv[0] === 'pellicle') throw new Error('not found')
    if (e.argv[0] === 'printenv') return e.argv[1] === 'GOBIN' ? ok('/opt/gobin\n') : ok('/home/x')
    if (e.argv[0] === '/opt/gobin/pellicle') return ok(JSON.stringify({ version: 1, path: '/data/pellicle/values.json', items: LIST }))
    throw new Error('not found')
  }) as never)
  on('session.start', (_, e) => ({ cwd: e.cwd }))
  await $.session.start({ cwd: '/', surface: 'terminal', isInteractive: true })
  const ui = await $.ui.mount(PANE)
  expect(await ui.find({ type: 'Text', text: /Alpha first/ })).toBeTruthy()
  expect(calls).toContain('/opt/gobin/pellicle')
  expect(calls).not.toContain('/home/x/go/bin/pellicle')
})

test('with capture on, an existing proposals directory is made private at start', { options: { captureCorrections: true } }, async ($, on) => {
  const shells: string[][] = []
  on('command.register', () => ({ value: { command: 'values' } }))
  on('tool.register', () => ({ value: undefined as never }))
  const pel = fakePellicle(LIST)
  on('process.run', ((h: unknown, e: Run) => {
    if (e.argv[0] === 'sh') {
      shells.push([...e.argv])
      return { value: { exitCode: 0, stdout: '', stderr: '', isStdoutTruncated: false, isStderrTruncated: false } }
    }
    return pel.run(h, e)
  }) as never)
  on('session.start', (_, e) => ({ cwd: e.cwd }))
  await $.session.start({ cwd: '/', surface: 'terminal', isInteractive: true })
  expect(shells.length).toBe(1)
  expect(shells[0]![2]).toContain('chmod 700 "$1"')
  expect(shells[0]![2]).toContain('chmod 600')
  expect(shells[0]![4]).toBe('/data/pellicle/proposals')
})

test('with capture off, start does not touch the proposals directory', async ($, on) => {
  let shells = 0
  on('command.register', () => ({ value: { command: 'values' } }))
  on('tool.register', () => ({ value: undefined as never }))
  const pel = fakePellicle(LIST)
  on('process.run', ((h: unknown, e: Run) => { if (e.argv[0] === 'sh') shells++; return pel.run(h, e) }) as never)
  on('session.start', (_, e) => ({ cwd: e.cwd }))
  await $.session.start({ cwd: '/', surface: 'terminal', isInteractive: true })
  expect(shells).toBe(0)
})
