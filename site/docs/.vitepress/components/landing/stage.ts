import { inject, type InjectionKey, type Ref } from 'vue'

/** What a room gives the demo it holds. */
export interface StageContext {
  /** True while the room is open. */
  active: Readonly<Ref<boolean>>
  /** Lumi, standing on the demo, hops for joy. */
  cheer: () => void
  /** Lumi leaves the demo, or comes back. */
  setAway: (away: boolean) => void
}

export const stageKey: InjectionKey<StageContext> = Symbol('landing stage')

export function useStage(): StageContext {
  const stage = inject(stageKey)
  if (!stage) throw new Error('A landing demo must sit in a LandingRoom.')
  return stage
}
