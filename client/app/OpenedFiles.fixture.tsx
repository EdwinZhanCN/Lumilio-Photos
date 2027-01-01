// Test fixture for the files the system opens a desktop app with
// (NativeUpload.test.tsx), which a headless run cannot send: the Upload dialog
// and a button that gives it two.
import { mount, View } from "nsh";
import { Button } from "lumilio-ui";
import { offerUpload, UploadDialog } from "../src/features/upload";
import { openedFiles } from "../src/platform/files";

mount(() => (
  <View class="flex-1 bg-bg">
    <Button label="Open" onPress={() => void offerUpload(openedFiles(["/photos/beach.jpg", "/photos/notes.txt"]))} />
    <UploadDialog />
  </View>
));
