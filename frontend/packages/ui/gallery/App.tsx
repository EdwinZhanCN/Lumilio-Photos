// lumilio-ui gallery (plan Phase 1 step 7): every component, variant and size
// in light and dark, with the states the controls have. Labels here are
// gallery fixtures, not product copy.
import { colorScheme, mount, setColorScheme, signal, Text, View } from "nsh";
import { Window } from "nsh/desktop";
import { Alert, Button, Field, Heading, Icon, IconButton, type ButtonVariant, type ControlSize } from "lumilio-ui";
import { Checkbox, Combobox, Progress, RadioList, Select, Slider, Switch, Tabs, ToggleGroup, Avatar } from "lumilio-ui/controls";
import { ConfirmDialog, ContextMenu, Dialog, Menu, Popover, Sheet, Tooltip } from "lumilio-ui/overlays";
import { Badge, Empty, ListItem, Separator, Skeleton, Spinner, Surface } from "lumilio-ui";
import { createToaster } from "lumilio-ui/toast";

const toaster = createToaster();

const variants: ButtonVariant[] = ["primary", "secondary", "ghost", "danger"];
const sizes: ControlSize[] = ["sm", "md"];

// nsh sets the appearance app-wide (setColorScheme); the gallery toggles it.
function Page() {
  const name = signal("");
  const pressed = signal(0);
  return (
    <View class="flex-1 gap-4 bg-bg p-6">
      <View class="flex-row items-center gap-3">
        <Heading level={2}>{colorScheme() === "light" ? "Light" : "Dark"}</Heading>
        <Button label="Toggle appearance" variant="ghost" size="sm" onPress={() => setColorScheme(colorScheme() === "light" ? "dark" : "light")} />
      </View>
      {sizes.map((size) => (
        <View class="flex-row flex-wrap gap-2">
          {variants.map((variant) => (
            <Button label={`${variant} ${size}`} variant={variant} size={size} onPress={() => pressed.set(pressed() + 1)} />
          ))}
          <Button label={`disabled ${size}`} size={size} disabled onPress={() => pressed.set(pressed() + 1)} />
          <Button label={`with icon ${size}`} size={size} leadingIcon="lucide/fingerprint-pattern" onPress={() => pressed.set(pressed() + 1)} />
          <IconButton label={`Settings ${size}`} size={size} icon={<Icon name="settings" />} onPress={() => pressed.set(pressed() + 1)} />
        </View>
      ))}
      <Text class="text-fg-muted text-sm">{`Pressed ${pressed()}`}</Text>
      <View class="flex-row gap-2">
        <Button label="Show toast" onPress={() => toaster.show({ title: "Saved", description: "3 photos moved", tone: "success", dismissLabel: "Dismiss" })} />
        <Button label="Show error toast" variant="danger" onPress={() => toaster.show({ title: "Upload failed", tone: "danger", action: { label: "Retry", onPress: () => pressed.set(pressed() + 1) }, dismissLabel: "Dismiss" })} />
      </View>
      <Field label="Name" value={name()} onChange={(value) => name.set(value)} />
      <Field label="Password" value="" masked error="Required" onChange={() => {}} />
      <Controls />
      <Overlays />
      <Views />
      <View testID="icons" class="flex-row flex-wrap gap-2 text-primary">
        {(["assets", "albums", "people", "music", "settings", "lucide/arrow-left"] as const).map((name) => (
          <Icon name={name} size={24} />
        ))}
      </View>
    </View>
  );
}

const options = [
  { value: "grid", title: "Grid" },
  { value: "list", title: "List" },
  { value: "map", title: "Map", disabled: true },
];

function Controls() {
  const checked = signal(false);
  const on = signal(true);
  const choice = signal<string | null>("grid");
  const tags = signal<string[]>([]);
  const tab = signal("grid");
  const layout = signal("list");
  const level = signal(40);
  const strategy = signal("date");
  return (
    <Surface testID="controls">
      <View class="gap-3">
        <View class="flex-row flex-wrap items-center gap-4">
          <Checkbox label="Include videos" checked={checked()} onChange={(value) => checked.set(value)} />
          <Switch label="Show captions" checked={on()} onChange={(value) => on.set(value)} />
          <Avatar name="Ada Lovelace" />
        </View>
        <Select label="View" options={options} value={choice()} onChange={(value) => choice.set(value)} />
        <Combobox label="Tags" options={options} value={tags()} multiple onChange={(value) => tags.set(value)} placeholder="Pick tags" />
        <Tabs label="Sections" options={options} value={tab()} onChange={(value) => tab.set(value)} />
        <ToggleGroup label="Layout" options={options} value={layout()} onChange={(value) => layout.set(value)} />
        <Slider label="Level" value={level()} onChange={(value) => level.set(value)} />
        <Progress label="Upload" value={level() / 100} />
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
        <Alert tone="warning" title="Storage recovery is required">Restore the Default Storage Location.</Alert>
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
  const entries = [{ id: "rename", label: "Rename" }, { id: "delete", label: "Delete", destructive: true }];
  return (
    <Surface testID="overlays">
      <View class="flex-row flex-wrap items-center gap-2">
        <Menu trigger={<Button label="Actions" onPress={() => {}} />} items={entries} onSelect={(id) => last.set(id)} />
        <ContextMenu items={entries} onSelect={(id) => last.set("context " + id)}>
          <View class="rounded-md border border-dashed border-border p-2"><Text class="text-sm text-fg-muted">Right-click me</Text></View>
        </ContextMenu>
        <Popover trigger={<Button label="Details" onPress={() => {}} />}><Text class="text-sm text-fg">Popover body</Text></Popover>
        <Tooltip text="More about this"><Text class="text-sm text-fg">Hover me</Text></Tooltip>
        <Button label="Open dialog" onPress={() => dialog.set(true)} />
        <Button label="Delete album" variant="danger" onPress={() => confirm.set(true)} />
        <Button label="Open sheet" onPress={() => sheet.set(true)} />
        <Text class="text-sm text-fg-muted">{`Last ${last()}`}</Text>
      </View>
      <Dialog title="Rename album" open={dialog()} onClose={() => dialog.set(false)} footer={<Button label="Done" variant="primary" onPress={() => dialog.set(false)} />}>
        <Text class="text-sm text-fg">Dialog body</Text>
      </Dialog>
      <ConfirmDialog title="Delete album?" description="Photos stay in the library." open={confirm()} confirmLabel="Delete" cancelLabel="Cancel" destructive onConfirm={() => last.set("deleted")} onClose={() => confirm.set(false)} />
      <Sheet title="Filters" open={sheet()} onClose={() => sheet.set(false)}><Text class="text-sm text-fg">Sheet body</Text></Sheet>
    </Surface>
  );
}

function Views() {
  return (
    <Surface testID="views">
      <View class="gap-2">
        <View class="flex-row gap-2"><Badge>Draft</Badge><Badge tone="accent">New</Badge><Badge tone="danger">Offline</Badge></View>
        <Separator />
        <ListItem title="Holiday 2026" description="128 photos" onPress={() => {}} />
        <View class="flex-row items-center gap-2"><Skeleton width={80} /><Skeleton width={24} height={24} round /><Spinner label="Loading" /></View>
        <Empty title="No albums yet" description="Create one from a selection." icon="albums" />
      </View>
    </Surface>
  );
}

function App() {
  return (
    <View class="flex-1">
      <Page />
      <toaster.Toaster />
    </View>
  );
}

mount(() => <Window id="main">{App}</Window>);
