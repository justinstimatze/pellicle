/** One standing value. `weight` (1 to 5) is how firmly it holds; `over` is what it wins over; `unless` is when it does not hold. */
export type Item = { name: string; weight: number; rule: string; over?: string; unless?: string }

declare module 'claude-code' {
  interface PluginState {
    pellicle: {
      values: Shaped<Item[] | null>
      cursor: number
      /** Why the list could not be read, or empty. */
      note: string
      /** The values file, as `pellicle values list --json` reports it. */
      path: string
      /** The selected row shows its full rule. */
      isOpen: boolean
      /** The last reply, kept only while capture is on. */
      lastAnswer: string
    }
  }
  interface McpToolInputs {
    mcp__pellicle__set: {
      changes?: { name: string; weight: number }[]
      add?: { name: string; rule: string; weight: number; over?: string; unless?: string }
      edit?: { name: string; rename?: string; rule?: string; over?: string; unless?: string }[]
      remove?: string[]
    }
  }
}
