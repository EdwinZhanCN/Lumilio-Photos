// Test fixture for a tag page's count under a moving browse scope
// (Collections.test.tsx): the real TagPage, and a control that moves the
// scope while it is open. Neither a tag's nor a classifier's page has one of
// its own (both read useTagAssetCount), so the scope can only move under
// them from elsewhere.
import { mount, View } from "nsh";
import { Window } from "nsh/desktop";
import { Button } from "lumilio-ui";
import { TagPage } from "../src/features/collections";
import { encodeTagKey } from "../src/features/collections/model/keys";
import { setBrowseRepositoryId } from "../src/lib/preferences";

const tagKey = encodeTagKey({ tagName: "beach", source: "user" });

function App() {
  return (
    <View class="flex-1 bg-bg">
      <View class="p-2">
        <Button label="Family scope" onPress={() => void setBrowseRepositoryId("repo-f")} />
      </View>
      <TagPage tagKey={tagKey} path={`/collections/tags/${tagKey}`} navigate={() => undefined} />
    </View>
  );
}

mount(() => <Window id="main">{App}</Window>);
