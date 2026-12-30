import type { State } from './tree'

export function Status({ state }: { state: State }) {
  return (
    <span className="ls-status" data-state={state}>
      {state}
    </span>
  )
}
