// Native inputs can consume editing keys before onKeyDown. Track the input's
// composition too, and keep a composing keystroke blocked through its submit
// even if the IME commits the candidate before dispatching that callback.
export function compositionGuard() {
  let composing = false;
  let composingKey = false;
  return {
    onCompositionChange(event: { composing: boolean }) {
      composing = event.composing;
    },
    onKeyDown(event: { isComposing: boolean }) {
      composingKey = event.isComposing;
    },
    onKeyUp() {
      composingKey = false;
    },
    blocked: () => composing || composingKey,
  };
}
