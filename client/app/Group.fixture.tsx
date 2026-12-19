// Test fixture for the Ledger Group's shared tracks (DesignGeometry.test.tsx):
// one row carries a state badge and an action, its siblings neither, and one
// column has no width (an `auto` track, sized by its widest cell or head).
import { mount, View } from "nsh";
import { Window } from "nsh/desktop";
import { Badge, Button } from "lumilio-ui";
import { Group, Row } from "../src/components/ledger";

function App() {
  return (
    <View class="flex-1 bg-bg p-6">
      <View style={{ width: 720 }}>
        <Group
          nameLabel="Repository"
          columns={[
            { label: "Assets", align: "right", width: 72 },
            { label: "Role" },
            { label: "Last scan", width: 132 },
          ]}
        >
          <Row testID="row-a" name="Family" cells={["1,240", "Primary", "Today"]} />
          <Row
            testID="row-b"
            name="Archive NAS"
            cells={["8,412", "Read-only mirror", "Yesterday"]}
            state={<Badge tone="warning" icon="lucide/triangle-alert">Offline</Badge>}
            action={<Button size="sm" label="Reconnect" onPress={() => {}} />}
          />
          <Row testID="row-c" name="Phone" cells={["37", "Imports", null]} />
        </Group>
      </View>
    </View>
  );
}

mount(() => <Window id="main">{App}</Window>);
