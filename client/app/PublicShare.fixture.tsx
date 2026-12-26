// The public share page alone, for Looks.test.tsx: a test opens no address.
import { mount } from "nsh";
import { Window } from "nsh/desktop";
import { PublicSharePage } from "../src/features/share/PublicSharePage";
import { loadPreferences } from "../src/lib/preferences";

void loadPreferences();
mount(() => <Window id="main">{() => <PublicSharePage token="tok" />}</Window>);
