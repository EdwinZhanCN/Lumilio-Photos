// lumilio-ui gallery (plan Phase 1 step 7): every component, variant and size
// in light and dark, with the states the controls have. Labels here are
// gallery fixtures, not product copy.
import { colorScheme, mount, Scroll, setColorScheme, signal, Text, View } from "nsh";
import { Window } from "nsh/desktop";
import {
  Alert,
  Badge,
  Button,
  ButtonGroup,
  Count,
  Empty,
  Field,
  FilterChips,
  Heading,
  Icon,
  IconButton,
  InlineEdit,
  Kbd,
  LabelText,
  Link,
  ListItem,
  PasswordInput,
  SearchField,
  Separator,
  Skeleton,
  Spinner,
  Surface,
  TextArea,
  TextLink,
  type ButtonVariant,
  type ControlSize,
} from "lumilio-ui";
import {
  Avatar,
  Checkbox,
  Combobox,
  Disclosure,
  Progress,
  RadioList,
  SegmentedControl,
  Select,
  Slider,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
  TableSectionRow,
  Tabs,
  ToggleGroup,
} from "lumilio-ui/controls";
import { ConfirmDialog, ContextMenu, Dialog, Menu, Popover, Sheet, Tooltip, type MenuEntry } from "lumilio-ui/overlays";
import { createToaster } from "lumilio-ui/toast";
import { AgentSpecimen } from "./AgentGallery";
import { IslandStates } from "./IslandStates";

const toaster = createToaster();

const variants: ButtonVariant[] = ["primary", "secondary", "ghost", "danger", "link"];
const sizes: ControlSize[] = ["sm", "md", "lg"];

// nsh sets the appearance app-wide (setColorScheme); the gallery toggles it.
function Page() {
  const name = signal("");
  const secret = signal("s3cr3t");
  const search = signal("");
  const submitted = signal("");
  const notes = signal("Warm light over the ridge.");
  const inlineTitle = signal("Summer Trip 2026");
  const pressed = signal(0);
  const dismissedAlert = signal(false);
  const chips = signal([
    { key: "camera", label: "Camera: X-T5" },
    { key: "year", label: "Year: 2026" },
  ]);

  return (
    <Scroll class="flex-1 bg-bg text-fg">
      <View class="gap-5 p-6">
        <View class="flex-row items-center gap-3">
          <Heading level={2}>{colorScheme() === "light" ? "Light" : "Dark"}</Heading>
          <Button label="Toggle appearance" variant="ghost" size="sm" onPress={() => setColorScheme(colorScheme() === "light" ? "dark" : "light")} />
          <Kbd>Ctrl K</Kbd>
          <Count value={pressed()} />
          <Count value={0} zeroMuted />
        </View>

        <Surface testID="buttons">
          <View class="gap-3">
            <Heading level={3}>Buttons & IconButtons</Heading>
            {sizes.map((size) => (
              <View class="flex-row flex-wrap items-center gap-2">
                {variants.map((variant) => (
                  <Button label={`${variant} ${size}`} variant={variant} size={size} onPress={() => pressed.set(pressed() + 1)} />
                ))}
                <Button label={`disabled ${size}`} size={size} disabled onPress={() => pressed.set(pressed() + 1)} />
                <Button label={`pending ${size}`} variant="primary" size={size} pending onPress={() => pressed.set(pressed() + 1)} />
                <Button label={`with icon ${size}`} size={size} leadingIcon="lucide/fingerprint-pattern" onPress={() => pressed.set(pressed() + 1)} />
                <IconButton label={`Settings ${size}`} size={size} icon={<Icon name="settings" />} onPress={() => pressed.set(pressed() + 1)} />
                <IconButton label={`Pinned ${size}`} size={size} variant="outline" pressed icon={<Icon name="lucide/check" />} onPress={() => pressed.set(pressed() + 1)} />
              </View>
            ))}
            <View class="flex-row flex-wrap items-center gap-3">
              <ButtonGroup label="Zoom controls">
                <Button size="sm" variant="ghost" label="Fit" onPress={() => pressed.set(pressed() + 1)} />
                <Button size="sm" variant="ghost" label="100%" onPress={() => pressed.set(pressed() + 1)} />
                <Button size="sm" variant="ghost" label="Fill" onPress={() => pressed.set(pressed() + 1)} />
              </ButtonGroup>
              <View class="flex-row items-center gap-1 rounded-md bg-media-black px-2 py-1">
                <IconButton label="On media" size="sm" onMedia icon={<Icon name="lucide/info" />} onPress={() => pressed.set(pressed() + 1)} />
                <IconButton label="On media active" size="sm" onMedia pressed icon={<Icon name="lucide/check" />} onPress={() => pressed.set(pressed() + 1)} />
              </View>
              <Button label="Show progress toast" size="sm" onPress={() => toaster.show({ title: "Saving", detail: () => `${pressed()} of 3`, dismissLabel: "Dismiss" })} />
              <Button label="Show toast" size="sm" onPress={() => toaster.show({ title: "Saved", description: "3 photos moved", tone: "success", dismissLabel: "Dismiss" })} />
              <Button
                label="Show error toast"
                size="sm"
                variant="danger"
                onPress={() => toaster.show({ title: "Upload failed", tone: "danger", action: { label: "Retry", onPress: () => pressed.set(pressed() + 1) }, dismissLabel: "Dismiss" })}
              />
            </View>
            <Text class="text-sm text-fg-muted">{`Pressed ${pressed()}`}</Text>
          </View>
        </Surface>

        <Surface testID="inputs">
          <View class="gap-3">
            <Heading level={3}>Inputs & InlineEdit</Heading>
            <Field label="Name" value={name()} placeholder="Ada Lovelace" onChange={(value) => name.set(value)} />
            <PasswordInput label="Password" value={secret()} error="Required" showPasswordLabel="Show password" hidePasswordLabel="Hide password" onChange={(value) => secret.set(value)} />
            <SearchField
              testID="gallery-search"
              label="Search assets"
              value={search()}
              trailing={<Kbd>Ctrl K</Kbd>}
              onChange={(value) => search.set(value)}
              onSubmit={(value) => submitted.set(value)}
            />
            <If when={submitted()}>
              <Text class="text-sm text-fg">{`Search: ${submitted()}`}</Text>
            </If>
            <TextArea label="Description" value={notes()} placeholder="Write a note" onCommit={(value) => notes.set(value)} />
            <View class="flex-row items-center gap-3">
              <Text class="text-xs font-medium text-fg-muted">Inline title</Text>
              <View class="w-64">
                <InlineEdit label="Album title" value={inlineTitle()} onCommit={(next) => inlineTitle.set(next)} />
              </View>
              <Text class="text-xs text-fg-muted">{`Title ${inlineTitle()}`}</Text>
            </View>
            <FilterChips
              chips={chips().map((chip) => ({
                key: chip.key,
                label: chip.label,
                removeLabel: `Remove ${chip.label}`,
                onRemove: () => chips.update((list) => list.filter((item) => item.key !== chip.key)),
              }))}
              clearAllLabel="Clear all"
              onClearAll={() => chips.set([])}
            />
          </View>
        </Surface>

        <Controls />
        <Overlays />
        <Views dismissedAlert={dismissedAlert()} onDismissAlert={() => dismissedAlert.set(true)} />
        <LedgerParts />
        <AgentSpecimen />
        <IslandStates />

        <View testID="icons" class="flex-row flex-wrap gap-2 text-primary">
          {(["assets", "albums", "people", "music", "settings", "lucide/arrow-left"] as const).map((iconName) => (
            <Icon name={iconName} size={24} />
          ))}
        </View>
      </View>
    </Scroll>
  );
}

const options = [
  { value: "grid", title: "Grid", count: 12 },
  { value: "list", title: "List", count: 4 },
  { value: "map", title: "Map", disabled: true },
];

function Controls() {
  const checked = signal(false);
  const on = signal(true);
  const choice = signal<string | null>("grid");
  const tags = signal<string[]>(["grid"]);
  const tab = signal("grid");
  const layout = signal("list");
  const mediaFilter = signal("all");
  const level = signal(40);
  const strategy = signal("date");
  const sort = signal<"asc" | "desc" | null>("asc");

  return (
    <Surface testID="controls">
      <View class="gap-3">
        <Heading level={3}>Controls, Progress, Disclosure & Table</Heading>
        <View class="flex-row flex-wrap items-center gap-4">
          <Checkbox label="Include videos" description="Also index clips and motion photos." checked={checked()} onChange={(value) => checked.set(value)} />
          <Switch label="Show captions" checked={on()} onChange={(value) => on.set(value)} />
          <Avatar name="Ada Lovelace" />
        </View>
        <View class="flex-row flex-wrap items-center gap-3">
          <View class="w-44">
            <Select label="View" size="md" options={options} value={choice()} onChange={(value) => choice.set(value)} />
          </View>
          <View class="w-40">
            <Select label="Compact select" size="sm" options={options} value={choice()} onChange={(value) => choice.set(value)} />
          </View>
          <View class="w-44">
            <Select label="Invalid select" invalid options={options} value={null} placeholder="Pick one" onChange={() => {}} />
          </View>
        </View>
        <Combobox label="Tags" options={options} value={tags()} multiple onChange={(value) => tags.set(value)} placeholder="Pick tags" />
        <Tabs label="Sections" options={options} value={tab()} onChange={(value) => tab.set(value)} />
        <View class="flex-row flex-wrap items-center gap-3">
          <ToggleGroup label="Layout" options={options} value={layout()} onChange={(value) => layout.set(value)} />
          <SegmentedControl
            label="Media filter"
            size="sm"
            value={mediaFilter()}
            onChange={(value) => mediaFilter.set(value)}
            options={[
              { value: "all", title: "All" },
              { value: "photos", title: "Photos" },
              { value: "videos", title: "Videos" },
            ]}
          />
          <SegmentedControl
            label="Appearance choice"
            size="md"
            value={mediaFilter()}
            onChange={(value) => mediaFilter.set(value)}
            options={[
              { value: "all", title: "System" },
              { value: "photos", title: "Light" },
              { value: "videos", title: "Dark" },
            ]}
          />
        </View>
        <Slider label="Level" value={level()} onChange={(value) => level.set(value)} />
        <View class="gap-2">
          <Progress label="Upload" value={level() / 100} />
          <Progress label="Capacity neutral" value={0.64} tone="neutral" />
          <Progress label="Percent 31" value={31} />
          <Progress label="Indeterminate" />
        </View>
        <Text class="text-sm text-fg-muted">{`State ${checked()} ${on()} ${choice()} ${tab()} ${layout()} ${Math.round(level())}`}</Text>
        <RadioList
          label="Storage layout"
          value={strategy()}
          onChange={(value) => strategy.set(value)}
          options={[
            { value: "date", title: "By date", description: "inbox/YYYY/MM/photo.jpg" },
            { value: "flat", title: "Single folder", description: "One directory." },
          ]}
        />
        <Text class="text-sm text-fg-muted">{`Strategy ${strategy()}`}</Text>
        <Disclosure title="Advanced storage details">
          <Text class="text-sm text-fg-muted">Hidden until expanded.</Text>
        </Disclosure>
        <Table label="Repositories" density="compact">
          <TableHead>
            <TableRow header>
              <TableHeaderCell sort={sort()} onSort={() => sort.set(sort() === "asc" ? "desc" : "asc")}>
                Repository
              </TableHeaderCell>
              <TableHeaderCell align="right" width={100}>
                Assets
              </TableHeaderCell>
              <TableHeaderCell align="right" width={100}>
                Failed
              </TableHeaderCell>
            </TableRow>
          </TableHead>
          <TableBody>
            <TableRow>
              <TableCell>Primary Repository</TableCell>
              <TableCell numeric>1,240</TableCell>
              <TableCell numeric zero>
                0
              </TableCell>
            </TableRow>
            <TableRow selected>
              <TableCell>Archive NAS</TableCell>
              <TableCell numeric>8,412</TableCell>
              <TableCell numeric muted>
                3
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
        <Alert tone="warning" title="Storage recovery is required">
          Restore the Default Storage Location.
        </Alert>
        <Alert tone="neutral">A note about this section.</Alert>
      </View>
    </Surface>
  );
}

function Overlays() {
  const dialog = signal(false);
  const confirm = signal(false);
  const sheet = signal(false);
  const last = signal("none");
  const entries: MenuEntry[] = [
    { id: "rename", label: "Rename" },
    { id: "pin", label: "Pinned", checked: true },
    {
      id: "move",
      label: "Move to",
      separatorBefore: true,
      children: [
        { id: "inbox", label: "Inbox" },
        { id: "archive", label: "Archive" },
      ],
    },
    { id: "delete", label: "Delete", destructive: true, separatorBefore: true },
  ];
  return (
    <Surface testID="overlays">
      <View class="flex-row flex-wrap items-center gap-2">
        <Menu trigger={<Button label="Actions" onPress={() => {}} />} items={entries} onSelect={(id) => last.set(id)} />
        <ContextMenu items={entries} onSelect={(id) => last.set("context " + id)}>
          <View class="rounded-md border border-dashed border-border p-2">
            <Text class="text-sm text-fg-muted">Right-click me</Text>
          </View>
        </ContextMenu>
        <Popover title="Details" trigger={<Button label="Details" onPress={() => {}} />}>
          <Text class="text-sm text-fg">Popover body</Text>
        </Popover>
        <Tooltip text="More about this">
          <Text class="text-sm text-fg">Hover me</Text>
        </Tooltip>
        <Button label="Open dialog" onPress={() => dialog.set(true)} />
        <Button label="Delete album" variant="danger" onPress={() => confirm.set(true)} />
        <Button label="Open sheet" onPress={() => sheet.set(true)} />
        <Text class="text-sm text-fg-muted">{`Last ${last()}`}</Text>
      </View>
      <Dialog
        title="Rename album"
        step="Step 1 of 2"
        closeLabel="Close dialog"
        open={dialog()}
        onClose={() => dialog.set(false)}
        footer={<Button label="Done" variant="primary" onPress={() => dialog.set(false)} />}
      >
        <Text class="text-sm text-fg">Dialog body</Text>
      </Dialog>
      <ConfirmDialog
        title="Delete album?"
        description="Photos stay in their Repository."
        open={confirm()}
        confirmLabel="Delete"
        cancelLabel="Cancel"
        destructive
        onConfirm={() => last.set("deleted")}
        onClose={() => confirm.set(false)}
      />
      <Sheet title="Filters" closeLabel="Close sheet" open={sheet()} onClose={() => sheet.set(false)}>
        <Text class="text-sm text-fg">Sheet body</Text>
      </Sheet>
    </Surface>
  );
}

function Views(props: { dismissedAlert: boolean; onDismissAlert: () => void }) {
  return (
    <Surface testID="views">
      <View class="gap-2">
        <View class="flex-row flex-wrap gap-2">
          <Badge>Draft</Badge>
          <Badge tone="accent">New</Badge>
          <Badge tone="success" icon="lucide/check">
            Healthy
          </Badge>
          <Badge tone="danger">Offline</Badge>
          <Badge variant="plain">Plain</Badge>
        </View>
        <If when={!props.dismissedAlert}>
          <Alert tone="success" title="Backup verified" dismissLabel="Dismiss alert" onDismiss={props.onDismissAlert}>
            All checksums match.
          </Alert>
        </If>
        <Separator />
        <ListItem title="Holiday 2026" description="128 photos" onPress={() => {}} />
        <View class="flex-row items-center gap-2">
          <Skeleton width={80} />
          <Skeleton width={24} height={24} round />
          <Spinner label="Loading" />
        </View>
        <Empty title="No albums yet" description="Create one from a selection." icon="albums" />
      </View>
    </Surface>
  );
}

/**
 * The shared parts that keep labels, links, tables and confirmations from
 * drifting (design-parity plan, systemic classes 1, 3 and 4): label type, a
 * link's states, a pressable table row whose own controls keep their presses,
 * a section row, and a confirmation that waits and keeps its error inside.
 */
function LedgerParts() {
  const last = signal("none");
  const confirming = signal(false);
  const failure = signal("");
  let attempts = 0;
  const remove = () => {
    failure.set("");
    attempts += 1;
    return attempts === 1
      ? Promise.reject(new Error("refused")).catch((error) => {
          failure.set("The Server refused.");
          throw error;
        })
      : Promise.resolve().then(() => last.set("removed"));
  };
  return (
    <Surface testID="ledger-parts">
      <View class="gap-3">
        <LabelText>Section eyebrow</LabelText>
        <View class="flex-row items-center gap-3">
          <Link label="Open storage" onPress={() => last.set("link")} class="px-1">
            <Text class="text-sm text-fg">Open storage</Text>
          </Link>
          <TextLink label="See all" onPress={() => last.set("see all")} />
          <Text class="text-sm text-fg-muted">{`Ledger ${last()}`}</Text>
        </View>
        <Table label="Tracks">
          <TableHead>
            <TableRow header>
              <TableHeaderCell>Track</TableHeaderCell>
              <TableHeaderCell width={40}>{""}</TableHeaderCell>
              <TableHeaderCell align="right" width={64}>
                Time
              </TableHeaderCell>
            </TableRow>
          </TableHead>
          <TableBody>
            <TableSectionRow>Disc 2</TableSectionRow>
            <TableRow label="Play Kyoto" onPress={() => last.set("row")}>
              <TableCell>Kyoto</TableCell>
              <TableCell width={40} interactive>
                <IconButton size="sm" label="Like Kyoto" icon={<Icon name="lucide/heart" />} onPress={() => last.set("like")} />
              </TableCell>
              <TableCell width={64} numeric muted>
                3:12
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
        <View class="flex-row">
          <Button label="Remove Kyoto" variant="danger" onPress={() => confirming.set(true)} />
        </View>
      </View>
      <ConfirmDialog
        open={confirming()}
        destructive
        title="Remove Kyoto?"
        description="The file stays on disk."
        confirmLabel="Remove Kyoto from the list"
        cancelLabel="Cancel"
        error={failure() || undefined}
        onConfirm={remove}
        onClose={() => confirming.set(false)}
      >
        <Text class="text-sm text-fg-muted">One track.</Text>
      </ConfirmDialog>
    </Surface>
  );
}

function App() {
  return (
    <View class="flex-1 bg-bg text-fg">
      <Page />
      <toaster.Toaster />
    </View>
  );
}

mount(() => <Window id="main">{App}</Window>);
