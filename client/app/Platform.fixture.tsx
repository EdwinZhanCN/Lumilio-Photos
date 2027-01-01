// Test fixture that names the platform the app runs on, which a test cannot
// ask for itself: a browser (--target web) ignores the one it opens with.
import { mount, platform, Text } from "nsh";

// No <Window>: nsh.json grants none to a desktop app yet.
mount(() => <Text>{`os=${platform.os}`}</Text>);
