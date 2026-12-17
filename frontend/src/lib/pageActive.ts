// Whether the page around is the one shown. The Shell keeps the pages of
// recent sections mounted and hidden while another shows (nsh's pattern for
// tabs: going back finds the page as it was left, its scroll, its filters
// and its loaded data). A hidden page contributes nothing to the Agent and
// binds no keys of its own.
import { context } from "nsh";

export const PageActive = context<() => boolean>(() => true);
