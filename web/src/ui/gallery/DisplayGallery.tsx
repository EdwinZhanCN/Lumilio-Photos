import { Download, TriangleAlert } from "lucide-react";
import { useState } from "react";
import { Button } from "../button";
import {
  Alert,
  Avatar,
  Badge,
  Count,
  Disclosure,
  Kbd,
  ProgressBar,
  Skeleton,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
  type TableSort,
} from "../display";
import { GallerySection, Specimen } from "./GallerySection";

const pipeline = [
  { stage: "Thumbnails", waiting: 0, running: 12, failed: 0, last: "2 minutes ago" },
  { stage: "Metadata", waiting: 140, running: 4, failed: 0, last: "Just now" },
  { stage: "Faces", waiting: 0, running: 0, failed: 3, last: "Yesterday" },
  { stage: "Captions", waiting: 0, running: 0, failed: 0, last: "Never" },
];

/** Gallery section for the display family: every variant and state. */
export function DisplayGallery() {
  const [sort, setSort] = useState<TableSort>(null);
  const [selected, setSelected] = useState<string | null>("Metadata");
  const [n, setN] = useState(12);
  const rows = [...pipeline].sort((a, b) =>
    sort === "desc" ? b.stage.localeCompare(a.stage) : a.stage.localeCompare(b.stage),
  );
  return (
    <GallerySection title="Display">
      <Specimen label="Badge outline">
        <Badge>RAW</Badge>
        <Badge tone="warning">Missing files</Badge>
        <Badge tone="danger">Failed</Badge>
        <Badge tone="success">Healthy</Badge>
        <Badge tone="accent">Selected</Badge>
        <Badge tone="warning" icon={<TriangleAlert />}>
          With icon
        </Badge>
      </Specimen>
      <Specimen label="Badge plain">
        <Badge variant="plain">Idle</Badge>
        <Badge variant="plain" tone="warning" icon={<TriangleAlert />}>
          Attention
        </Badge>
        <Badge variant="plain" tone="danger">
          Failed
        </Badge>
        <Badge variant="plain" tone="success">
          Done
        </Badge>
        <Badge variant="plain" tone="accent">
          Running
        </Badge>
      </Specimen>
      <div className="flex flex-col gap-2">
        <span className="text-label text-fg-subtle">Alert</span>
        <Alert title="Heads up">Neutral note about this section.</Alert>
        <Alert tone="warning" title="Storage is almost full">
          Free some space before the next import.
        </Alert>
        <Alert
          tone="danger"
          title="Could not reach the Storage Location"
          action={<Button size="sm">Retry</Button>}
          onDismiss={() => {}}
        >
          The folder is not mounted.
        </Alert>
        <Alert tone="success">Everything is indexed.</Alert>
      </div>
      <Specimen label="Skeleton">
        <Skeleton className="h-4 w-32" />
        <Skeleton className="size-12" />
        <Skeleton className="h-8 w-48" />
      </Specimen>
      <div className="flex max-w-md flex-col gap-3">
        <span className="text-label text-fg-subtle">ProgressBar</span>
        <ProgressBar value={0} aria-label="Empty" />
        <ProgressBar value={31} aria-label="Quantity" />
        <ProgressBar value={64} tone="accent" aria-label="Work in progress" />
        <ProgressBar value={100} aria-label="Full" />
        <ProgressBar indeterminate aria-label="Unknown length" />
      </div>
      <Specimen label="Kbd">
        <Kbd>⌘K</Kbd>
        <Kbd>Esc</Kbd>
      </Specimen>
      <Specimen label="Avatar sizes, image and fallback">
        {([20, 24, 32, 64] as const).map((size) => (
          <Avatar key={size} name="Ada Lovelace" size={size} />
        ))}
        <Avatar name="Grace Hopper" src="/missing-avatar.png" size={32} />
      </Specimen>
      <Specimen label="Count">
        <Count value={n} />
        <Count value={0} zeroMuted />
        <Count value={1234567} />
        <Button size="sm" onClick={() => setN(n + 1)} leadingIcon={<Download />}>
          Add one
        </Button>
      </Specimen>
      <div className="flex flex-col gap-2">
        <span className="text-label text-fg-subtle">Disclosure</span>
        <Disclosure title="Details" defaultOpen>
          Visible by default.
        </Disclosure>
        <Disclosure title="More">Folded away.</Disclosure>
      </div>
      <div className="flex flex-col gap-2">
        <span className="text-label text-fg-subtle">
          Table, Processing pipeline: narrow the window and Running, then Last activity, step aside
        </span>
        <Table>
          <TableHead>
            <TableRow>
              <TableHeaderCell sort={sort} onSort={() => setSort(sort === "asc" ? "desc" : "asc")}>
                Stage
              </TableHeaderCell>
              <TableHeaderCell align="right" width={96}>
                Waiting
              </TableHeaderCell>
              <TableHeaderCell align="right" width={96} hideBelow="sm">
                Running
              </TableHeaderCell>
              <TableHeaderCell align="right" width={96}>
                Failed
              </TableHeaderCell>
              <TableHeaderCell align="right" width={140} hideBelow="lg">
                Last activity
              </TableHeaderCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {rows.map((row) => (
              <TableRow
                key={row.stage}
                selected={selected === row.stage}
                onClick={() => setSelected(row.stage)}
              >
                <TableCell wrap className="font-medium">
                  {row.stage}
                </TableCell>
                <TableCell numeric zero={row.waiting === 0}>
                  {row.waiting}
                </TableCell>
                <TableCell numeric zero={row.running === 0} hideBelow="sm">
                  {row.running}
                </TableCell>
                <TableCell
                  numeric
                  zero={row.failed === 0}
                  className={row.failed > 0 ? "text-danger" : undefined}
                >
                  {row.failed}
                </TableCell>
                <TableCell numeric muted hideBelow="lg">
                  {row.last}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
        <span className="text-label text-fg-subtle">Table, compact and bare</span>
        <Table density="compact" bare>
          <TableBody>
            <TableRow>
              <TableCell mono>IMG_0001.RAF</TableCell>
              <TableCell numeric muted>
                24.1 MB
              </TableCell>
            </TableRow>
            <TableRow>
              <TableCell mono>IMG_0002.RAF</TableCell>
              <TableCell numeric muted>
                23.8 MB
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
      </div>
    </GallerySection>
  );
}
