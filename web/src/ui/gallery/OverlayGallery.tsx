import { useState } from "react";
import {
  Copy,
  FolderInput,
  MoreHorizontal,
  Pencil,
  Share2,
  SlidersHorizontal,
  Trash2,
} from "lucide-react";
import {
  Button,
  ConfirmDialog,
  ContextMenu,
  Dialog,
  Drawer,
  IconButton,
  Menu,
  MenuCheckboxItem,
  MenuItem,
  MenuLabel,
  MenuRadioGroup,
  MenuRadioItem,
  MenuSeparator,
  MenuSub,
  Popover,
  Tooltip,
  type DialogSize,
  type DrawerSide,
} from "..";
import { GallerySection, Specimen } from "./GallerySection";

type DialogKind = DialogSize | "stepped" | "error" | "form" | null;

function MenuItems() {
  const [checked, setChecked] = useState(true);
  const [sort, setSort] = useState("date");
  return (
    <>
      <MenuLabel>Album</MenuLabel>
      <MenuItem icon={<Pencil />} shortcut="⌘E">
        Rename
      </MenuItem>
      <MenuItem icon={<Copy />}>Duplicate</MenuItem>
      <MenuItem icon={<Share2 />} disabled>
        Share
      </MenuItem>
      <MenuSub label="Move to" icon={<FolderInput />}>
        <MenuItem>Family</MenuItem>
        <MenuItem>Travel</MenuItem>
      </MenuSub>
      <MenuSeparator />
      <MenuCheckboxItem checked={checked} onCheckedChange={setChecked}>
        Show hidden
      </MenuCheckboxItem>
      <MenuRadioGroup value={sort} onValueChange={setSort}>
        <MenuRadioItem value="date">Sort by date</MenuRadioItem>
        <MenuRadioItem value="name">Sort by name</MenuRadioItem>
      </MenuRadioGroup>
      <MenuSeparator />
      <MenuItem danger icon={<Trash2 />}>
        Delete
      </MenuItem>
    </>
  );
}

/** Gallery section for the overlay family: every variant and state. */
export function OverlayGallery() {
  const [dialog, setDialog] = useState<DialogKind>(null);
  const [confirm, setConfirm] = useState<"danger" | "default" | null>(null);
  const [drawer, setDrawer] = useState<DrawerSide | null>(null);
  const [pending, setPending] = useState(false);
  const [step, setStep] = useState(1);
  const closeDialog = () => setDialog(null);

  return (
    <GallerySection title="Overlays">
      <Specimen label="Dialog sizes">
        {(["sm", "md", "lg"] as const).map((size) => (
          <Button key={size} onClick={() => setDialog(size)}>
            {`Dialog ${size}`}
          </Button>
        ))}
        <Button onClick={() => setDialog("stepped")}>Stepped</Button>
        <Button onClick={() => setDialog("error")}>With error and pending</Button>
        <Button onClick={() => setDialog("form")}>Form submit</Button>
      </Specimen>

      <Dialog
        open={dialog === "sm" || dialog === "md" || dialog === "lg"}
        onOpenChange={(open) => !open && closeDialog()}
        title="New album"
        description="Albums group assets without moving them."
        size={dialog === "sm" || dialog === "md" || dialog === "lg" ? dialog : "md"}
        primaryAction={{ label: "Create album", onClick: closeDialog }}
      >
        <p className="text-body">Body content scrolls when it is taller than the screen.</p>
      </Dialog>
      <Dialog
        open={dialog === "stepped"}
        onOpenChange={(open) => !open && closeDialog()}
        title="Connect a Storage Location"
        step={{ current: step, total: 3 }}
        secondaryAction={step > 1 ? { label: "Back", onClick: () => setStep(step - 1) } : undefined}
        primaryAction={{
          label: step < 3 ? "Next" : "Finish",
          onClick: () => (step < 3 ? setStep(step + 1) : closeDialog()),
        }}
      >
        <p className="text-body">Step content.</p>
      </Dialog>
      <Dialog
        open={dialog === "error"}
        onOpenChange={(open) => !open && closeDialog()}
        title="Save changes"
        error={<p className="text-body text-danger">The Repository is not reachable.</p>}
        primaryAction={{
          label: "Save",
          pending,
          onClick: () => {
            setPending(true);
            window.setTimeout(() => setPending(false), 1500);
          },
        }}
        dismissible={!pending}
      >
        <p className="text-body">Pending blocks Escape, the backdrop, Close, and Cancel.</p>
      </Dialog>
      <Dialog
        open={dialog === "form"}
        onOpenChange={(open) => !open && closeDialog()}
        title="Rename"
        primaryAction={{ label: "Rename", form: "gallery-rename" }}
      >
        <form
          id="gallery-rename"
          onSubmit={(event) => {
            event.preventDefault();
            closeDialog();
          }}
        >
          <input
            aria-label="Name"
            className="h-8 w-full rounded-md border border-border-strong bg-transparent px-3 text-body"
          />
        </form>
      </Dialog>

      <Specimen label="ConfirmDialog">
        <Button variant="danger" onClick={() => setConfirm("danger")}>
          Danger
        </Button>
        <Button onClick={() => setConfirm("default")}>Default</Button>
      </Specimen>
      <ConfirmDialog
        open={confirm !== null}
        onOpenChange={(open) => !open && setConfirm(null)}
        title={confirm === "danger" ? "Delete 12 assets permanently?" : "Replace the cover?"}
        description={
          confirm === "danger"
            ? "This cannot be undone."
            : "The current cover is kept in the album."
        }
        confirmLabel={confirm === "danger" ? "Delete 12 assets" : "Replace cover"}
        tone={confirm === "danger" ? "danger" : "default"}
        onConfirm={() => setConfirm(null)}
      />

      <Specimen label="Menu, all item kinds">
        <Menu trigger={<IconButton label="More" icon={<MoreHorizontal />} />}>
          <MenuItems />
        </Menu>
        <Menu trigger={<Button>Align end, top</Button>} align="end" side="top">
          <MenuItem>One</MenuItem>
          <MenuItem>Two</MenuItem>
        </Menu>
      </Specimen>

      <Specimen label="ContextMenu">
        <ContextMenu content={<MenuItems />}>
          <div className="flex h-24 w-64 items-center justify-center rounded-lg border border-dashed border-border text-body text-fg-muted">
            Right click here
          </div>
        </ContextMenu>
      </Specimen>

      <Specimen label="Popover">
        <Popover
          trigger={<Button leadingIcon={<SlidersHorizontal />}>Filter</Button>}
          title="Filter"
        >
          <p className="text-body text-fg-muted">Popover content stays in the viewport.</p>
        </Popover>
        <Popover trigger={<Button>Align end</Button>} align="end">
          <p className="text-body">Without a title.</p>
        </Popover>
      </Specimen>

      <Specimen label="Drawer sides">
        {(["left", "right", "bottom"] as const).map((side) => (
          <Button key={side} onClick={() => setDrawer(side)}>
            {`Drawer ${side}`}
          </Button>
        ))}
      </Specimen>
      <Drawer
        open={drawer !== null}
        onOpenChange={(open) => !open && setDrawer(null)}
        side={drawer ?? "right"}
        title="Filters"
      >
        <p className="text-body text-fg-muted">Drawer content.</p>
      </Drawer>

      <Specimen label="Tooltip sides">
        {(["top", "bottom", "left", "right"] as const).map((side) => (
          <Tooltip key={side} content={`Tooltip on the ${side}`} side={side}>
            <Button>{side}</Button>
          </Tooltip>
        ))}
      </Specimen>
    </GallerySection>
  );
}
