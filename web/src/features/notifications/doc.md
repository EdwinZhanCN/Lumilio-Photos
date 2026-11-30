# Notifications

Notifications is the narrow feature facade for application-wide
notifications. It exposes product commands and navigation surfaces while
the cross-cutting notification runtime remains owned by `GlobalContext`.

## State

Notification history is in-memory session state in `GlobalContext`. This
feature has no Query data, feature store, URL state, or browser persistence.
[Notifications](./components/Notifications.tsx) mounts presentation only; it does not own records.

## Flows

```mermaid
flowchart TD
    FEATURE["product feature"] --> MESSAGE["useMessage"]
    MESSAGE --> GLOBAL["GlobalContext history"]
    MESSAGE --> TOAST["Sonner toast"]
    TOAST --> READ["mark record read"]
    NAV["app navigation"] --> CENTER["MessageCenter"]
    CENTER --> GLOBAL
```

Product workflows call [useMessage](./hooks/useMessage.ts). The same event is appended to the
global history and shown as a toast; dismissing the toast marks its matching
record read. [MessageCenter](./components/MessageCenter.tsx) renders recent history and read/clear
commands in the top bar as a popover of rows, newest first, each a sentence
with when it happened; closing it marks the shown rows read and "See all"
opens Processing. [Notifications](./components/Notifications.tsx) mounts the process-wide
[Toaster](./components/Toaster.tsx), drawn with the project tokens (raised surface, hairline,
overlay shadow, five seconds) on the toast layer, so a toast and its action
stay usable above an open dialog.

## Data

There is no backend contract. Notification type, message, duration, read
state, and clearing are runtime values supplied through `GlobalContext`.
The root `index.ts` exports [useMessage](./hooks/useMessage.ts), [MessageCenter](./components/MessageCenter.tsx), and
[Notifications](./components/Notifications.tsx); the toaster implementation remains private to app
composition.
