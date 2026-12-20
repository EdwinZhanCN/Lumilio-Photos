// Test fixture for a Ledger Group's least name width (DesignGeometry.test.tsx):
// the same backups-like group at two widths. At 720 px its rows give the name
// column 160 px beside the cells; at 480 px they cannot, and the rows stack.
import { mount, View } from "nsh";
import { Window } from "nsh/desktop";
import { Button } from "lumilio-ui";
import { Group, Row } from "../src/components/ledger";

function Backups(props: { testID: string; width: number }) {
  return (
    <View style={{ width: props.width }}>
      <Group
        testID={props.testID}
        nameLabel="Backup"
        nameMinWidth={160}
        columns={[
          { label: "Created", width: 110 },
          { label: "Size", align: "right", width: 72 },
          { label: "Version", width: 72 },
        ]}
      >
        <Row
          testID={`${props.testID}-row`}
          name="Snapshot"
          mono="20261220T005348.994155Z-library.sqlite3"
          cells={["now", "1.74 MB", "dev"]}
          action={<Button size="sm" label="Restore" onPress={() => {}} />}
        />
      </Group>
    </View>
  );
}

function App() {
  return (
    <View class="flex-1 gap-6 bg-bg p-6">
      <Backups testID="wide" width={720} />
      <Backups testID="narrow" width={480} />
    </View>
  );
}

mount(() => <Window id="main">{App}</Window>);
