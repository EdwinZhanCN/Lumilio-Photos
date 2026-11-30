import { useState } from "react";
import { describe, expect, it, vi } from "vitest";
import { render } from "vitest-browser-react";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
  type TableSort,
} from "@lumilio/ui";

function Sortable() {
  const [sort, setSort] = useState<TableSort>(null);
  return (
    <Table>
      <TableHead>
        <TableRow>
          <TableHeaderCell
            sort={sort}
            onSort={() => setSort((s) => (s === "asc" ? "desc" : "asc"))}
          >
            Stage
          </TableHeaderCell>
        </TableRow>
      </TableHead>
      <TableBody>
        <TableRow>
          <TableCell>Thumbnails</TableCell>
        </TableRow>
      </TableBody>
    </Table>
  );
}

describe("Table", () => {
  it("toggles sort through the header button and sets aria-sort", async () => {
    const screen = await render(<Sortable />);
    const header = screen.getByRole("columnheader");
    await expect.element(header).toHaveAttribute("aria-sort", "none");
    await screen.getByRole("button", { name: "Stage" }).click();
    await expect.element(header).toHaveAttribute("aria-sort", "ascending");
    await screen.getByRole("button", { name: "Stage" }).click();
    await expect.element(header).toHaveAttribute("aria-sort", "descending");
  });

  it("activates a row by click and by Enter", async () => {
    const onClick = vi.fn();
    const screen = await render(
      <Table>
        <TableBody>
          <TableRow onClick={onClick}>
            <TableCell>Row</TableCell>
          </TableRow>
        </TableBody>
      </Table>,
    );
    const row = screen.getByRole("row");
    await row.click();
    expect(onClick).toHaveBeenCalledTimes(1);
    (row.element() as HTMLElement).focus();
    await expect.element(row).toHaveFocus();
    const { userEvent } = await import("vitest/browser");
    await userEvent.keyboard("{Enter}");
    expect(onClick).toHaveBeenCalledTimes(2);
  });

  it("right-aligns numeric cells", async () => {
    const screen = await render(
      <Table>
        <TableBody>
          <TableRow>
            <TableCell numeric>42</TableCell>
          </TableRow>
        </TableBody>
      </Table>,
    );
    const cell = screen.getByRole("cell");
    await expect.element(cell).toHaveClass("text-right");
    await expect.element(cell).toHaveClass("tabular-nums");
  });
});
