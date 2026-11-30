import { describe, expect, it } from "vitest";
import { render } from "vitest-browser-react";
import { Field, Input, Textarea, PasswordInput } from "@lumilio/ui";

describe("Field", () => {
  it("labels the control and points aria-describedby at the hint", async () => {
    const screen = await render(
      <Field label="Name" hint="Shown on the share page.">
        <Input />
      </Field>,
    );
    const input = screen.getByLabelText("Name");
    const hint = screen.getByText("Shown on the share page.");
    await expect.element(input).toBeInTheDocument();
    await expect.element(input).toHaveAttribute("aria-describedby", hint.element().id);
    await expect.element(input).not.toHaveAttribute("aria-invalid");
  });

  it("replaces the hint with the error and marks the control invalid", async () => {
    const screen = await render(
      <Field label="Name" hint="A hint." error="Name is taken.">
        <Input />
      </Field>,
    );
    const input = screen.getByLabelText("Name");
    const error = screen.getByText("Name is taken.").element().closest("p") as HTMLElement;
    await expect.element(input).toHaveAttribute("aria-invalid", "true");
    await expect.element(input).toHaveAttribute("aria-describedby", error.id);
    expect(screen.getByText("A hint.").elements()).toHaveLength(0);
  });

  it("passes required and disabled to the control", async () => {
    const screen = await render(
      <Field label="Title" required disabled>
        <Input />
      </Field>,
    );
    const input = screen.getByLabelText("Title");
    await expect.element(input).toBeRequired();
    await expect.element(input).toBeDisabled();
  });

  it("wires Textarea and PasswordInput the same way", async () => {
    const screen = await render(
      <>
        <Field label="Notes" error="Too long.">
          <Textarea />
        </Field>
        <Field label="Secret">
          <PasswordInput />
        </Field>
      </>,
    );
    await expect.element(screen.getByLabelText("Notes")).toHaveAttribute("aria-invalid", "true");
    const secret = screen.getByLabelText("Secret");
    await expect.element(secret).toHaveAttribute("type", "password");
    await screen.getByRole("button", { name: "Show password" }).click();
    await expect.element(secret).toHaveAttribute("type", "text");
    await expect.element(screen.getByRole("button", { name: "Hide password" })).toBeVisible();
  });

  it("forwards the ref and native props to the input", async () => {
    let node: HTMLInputElement | null = null;
    const screen = await render(
      <Input
        ref={(element) => {
          node = element;
        }}
        placeholder="Search"
        aria-label="Search"
        size="sm"
      />,
    );
    await expect.element(screen.getByPlaceholder("Search")).toBeVisible();
    expect(node).toBeInstanceOf(HTMLInputElement);
  });
});
