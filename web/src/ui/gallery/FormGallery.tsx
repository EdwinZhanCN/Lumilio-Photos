import { Search } from "lucide-react";
import { useState } from "react";
import { Kbd } from "../display";
import {
  Checkbox,
  Combobox,
  Field,
  InlineEdit,
  Input,
  PasswordInput,
  RadioGroup,
  SegmentedControl,
  Select,
  Slider,
  Switch,
  TabPanel,
  Tabs,
  Textarea,
  type ControlSize,
} from "../form";
import { GallerySection, Specimen } from "./GallerySection";

const sizes: ControlSize[] = ["sm", "md", "lg"];

const layouts = [
  { value: "grid", label: "Grid" },
  { value: "list", label: "List" },
  { value: "map", label: "Map" },
  { value: "year", label: "Years", disabled: true },
];

const people = [
  { value: "ada", label: "Ada Lovelace" },
  { value: "alan", label: "Alan Turing" },
  { value: "grace", label: "Grace Hopper" },
  { value: "edsger", label: "Edsger Dijkstra" },
];

/** Gallery section for the form family: every variant and state. */
export function FormGallery() {
  const [checked, setChecked] = useState(true);
  const [on, setOn] = useState(false);
  const [radio, setRadio] = useState("copy");
  const [volume, setVolume] = useState(40);
  const [layout, setLayout] = useState<string | null>("grid");
  const [person, setPerson] = useState<string | null>(null);
  const [crew, setCrew] = useState<string[]>(["ada", "grace"]);
  const [segment, setSegment] = useState("grid");
  const [segmentSm, setSegmentSm] = useState("list");
  const [tab, setTab] = useState("all");
  const [name, setName] = useState("Summer trip");
  const [fails, setFails] = useState("Needs a retry");

  return (
    <GallerySection title="Forms">
      <Specimen label="Input sizes">
        {sizes.map((size) => (
          <Input key={size} size={size} placeholder={`Size ${size}`} aria-label={`Input ${size}`} />
        ))}
      </Specimen>
      <Specimen label="Input with icon and trailing, invalid, disabled">
        <Input
          leadingIcon={<Search />}
          trailing={<Kbd>⌘K</Kbd>}
          placeholder="Search"
          aria-label="Search"
        />
        <Input invalid defaultValue="Wrong" aria-label="Invalid input" />
        <Input disabled defaultValue="Disabled" aria-label="Disabled input" />
      </Specimen>
      <Specimen label="Field: default, hint, error, required, disabled">
        <Field label="Name">
          <Input />
        </Field>
        <Field label="Album" hint="Shown on the share page.">
          <Input defaultValue="Family" />
        </Field>
        <Field label="Slug" error="That address is already used.">
          <Input defaultValue="family" />
        </Field>
        <Field label="Title" required>
          <Input />
        </Field>
        <Field label="Owner" disabled hint="Only an administrator can change this.">
          <Input defaultValue="Ada" />
        </Field>
      </Specimen>
      <Specimen label="Field: horizontal">
        <Field label="Display name" hint="Visible to everyone." orientation="horizontal">
          <Input defaultValue="Ada" />
        </Field>
      </Specimen>
      <Specimen label="Textarea, password">
        <Field label="Notes" hint="Optional.">
          <Textarea rows={3} />
        </Field>
        <Field label="Notes" error="Too long.">
          <Textarea rows={3} defaultValue="Very long" />
        </Field>
        <Field label="Password" required>
          <PasswordInput defaultValue="secret" />
        </Field>
        <PasswordInput size="sm" disabled aria-label="Disabled password" />
      </Specimen>
      <Specimen label="Checkbox: off, on, indeterminate, with description, disabled">
        <Checkbox aria-label="Off" checked={false} onCheckedChange={() => {}} />
        <Checkbox label="Keep originals" checked={checked} onCheckedChange={setChecked} />
        <Checkbox label="Some selected" indeterminate />
        <Checkbox
          label="Include subfolders"
          description="Files in folders below this one are imported too."
          defaultChecked
        />
        <Checkbox label="Disabled" disabled />
        <Checkbox label="Disabled on" disabled defaultChecked />
      </Specimen>
      <Specimen label="Switch: off, on, with description, disabled">
        <Switch label="Auto backup" checked={on} onCheckedChange={setOn} />
        <Switch label="Share" defaultChecked />
        <Switch label="Face grouping" description="Runs on this device only." />
        <Switch label="Locked" disabled />
        <Switch label="Locked on" disabled defaultChecked />
      </Specimen>
      <Specimen label="RadioGroup: vertical, horizontal, disabled option">
        <RadioGroup
          aria-label="Import mode"
          value={radio}
          onValueChange={setRadio}
          options={[
            { value: "copy", label: "Copy", description: "Keep the original where it is." },
            { value: "move", label: "Move" },
            { value: "link", label: "Link", disabled: true },
          ]}
        />
        <RadioGroup
          aria-label="Order"
          orientation="horizontal"
          defaultValue="new"
          options={[
            { value: "new", label: "Newest" },
            { value: "old", label: "Oldest" },
          ]}
        />
      </Specimen>
      <Specimen label="Slider: default, disabled">
        <div className="w-64">
          <Slider aria-label="Zoom" value={volume} onValueChange={setVolume} />
        </div>
        <div className="w-64">
          <Slider aria-label="Locked" defaultValue={60} disabled />
        </div>
      </Specimen>
      <Specimen label="Select sizes, placeholder, invalid, disabled">
        {sizes.map((size) => (
          <div key={size} className="w-40">
            <Select
              size={size}
              aria-label={`Select ${size}`}
              value={layout}
              onValueChange={setLayout}
              options={layouts}
            />
          </div>
        ))}
        <div className="w-40">
          <Select aria-label="Empty select" placeholder="Choose a layout" options={layouts} />
        </div>
        <div className="w-40">
          <Select aria-label="Invalid select" invalid defaultValue="list" options={layouts} />
        </div>
        <div className="w-40">
          <Select aria-label="Disabled select" disabled defaultValue="list" options={layouts} />
        </div>
      </Specimen>
      <Specimen label="Combobox: single, multiple, loading, disabled">
        <div className="w-60">
          <Combobox
            aria-label="Person"
            placeholder="Find a person"
            value={person}
            onValueChange={setPerson}
            options={people}
          />
        </div>
        <div className="w-72">
          <Combobox
            multiple
            aria-label="People"
            placeholder="Add people"
            value={crew}
            onValueChange={setCrew}
            options={people}
          />
        </div>
        <div className="w-60">
          <Combobox aria-label="Searching" loading placeholder="Searching" options={people} />
        </div>
        <div className="w-60">
          <Combobox aria-label="Disabled" disabled placeholder="Disabled" options={people} />
        </div>
      </Specimen>
      <Specimen label="SegmentedControl: md, sm with icons, disabled">
        <SegmentedControl
          aria-label="Layout"
          value={segment}
          onValueChange={setSegment}
          options={[
            { value: "grid", label: "Grid" },
            { value: "list", label: "List" },
            { value: "map", label: "Map" },
          ]}
        />
        <SegmentedControl
          size="sm"
          aria-label="Layout small"
          value={segmentSm}
          onValueChange={setSegmentSm}
          options={[
            { value: "grid", label: "Grid" },
            { value: "list", label: "List" },
          ]}
        />
        <SegmentedControl
          aria-label="Layout disabled"
          disabled
          defaultValue="grid"
          options={[
            { value: "grid", label: "Grid" },
            { value: "list", label: "List" },
          ]}
        />
      </Specimen>
      <Specimen label="Tabs: counts, zero count hidden, disabled tab">
        <div className="w-full">
          <Tabs
            aria-label="Views"
            value={tab}
            onValueChange={setTab}
            tabs={[
              { value: "all", label: "All", count: 301 },
              { value: "faces", label: "Faces", count: 0 },
              { value: "places", label: "Places", count: 12 },
              { value: "locked", label: "Locked", disabled: true },
            ]}
          />
          <div className="pt-3 text-body text-fg-muted">
            <TabPanel value="all" active={tab}>
              Everything in the Repository.
            </TabPanel>
            <TabPanel value="faces" active={tab}>
              People found in your photographs.
            </TabPanel>
            <TabPanel value="places" active={tab}>
              Where the photographs were taken.
            </TabPanel>
          </div>
        </div>
      </Specimen>
      <Specimen label="InlineEdit: value, empty, validation, failing commit">
        <div className="w-60">
          <InlineEdit
            aria-label="Album name"
            value={name}
            onCommit={async (next) => {
              await new Promise((resolve) => setTimeout(resolve, 600));
              setName(next);
            }}
            validate={(next) => (next.trim() ? null : "A name cannot be empty.")}
          />
        </div>
        <div className="w-60">
          <InlineEdit
            aria-label="Caption"
            value=""
            placeholder="Add a caption"
            onCommit={() => {}}
          />
        </div>
        <div className="w-60">
          <InlineEdit
            aria-label="Failing name"
            value={fails}
            onCommit={async (next) => {
              await new Promise((resolve) => setTimeout(resolve, 400));
              if (next.length < 20) throw new Error("The server refused this name.");
              setFails(next);
            }}
          />
        </div>
      </Specimen>
    </GallerySection>
  );
}
