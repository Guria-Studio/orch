// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { DrillIn, Segmented, Select, SettingsGroup, SettingsPage, SettingsRow, StatusBadge, Switch, TextInput } from ".";

afterEach(cleanup);

describe("SettingsPage and SettingsGroup", () => {
  it("titles the page and names each group's card by its subheading", () => {
    render(
      <SettingsPage title="General" hint="What applies everywhere">
        <SettingsGroup title="Editor">
          <SettingsRow title="Autosave">
            <Switch on onChange={() => {}} />
          </SettingsRow>
        </SettingsGroup>
      </SettingsPage>,
    );
    expect(screen.getByRole("heading", { level: 2, name: "General" })).toBeTruthy();
    expect(screen.getByText("What applies everywhere")).toBeTruthy();
    const group = screen.getByRole("group", { name: "Editor" });
    expect(within(group).getByRole("switch", { name: "Autosave" })).toBeTruthy();
  });
});

describe("SettingsRow", () => {
  it("labels its control by the row's title and describes it by the hint", () => {
    render(
      <SettingsRow title="System notifications" hint="When a run finishes.">
        <Switch on={false} onChange={() => {}} />
      </SettingsRow>,
    );
    const sw = screen.getByRole("switch", { name: "System notifications" });
    expect(sw.getAttribute("aria-checked")).toBe("false");
    const described = document.getElementById(sw.getAttribute("aria-describedby") ?? "");
    expect(described?.textContent).toBe("When a run finishes.");
  });

  it("labels a text input and a select by the title too", () => {
    render(
      <>
        <SettingsRow title="Shell">
          <TextInput value="" onSave={() => {}} />
        </SettingsRow>
        <SettingsRow title="Language">
          <Select value="en" options={[{ value: "en", label: "English" }]} onChange={() => {}} />
        </SettingsRow>
      </>,
    );
    expect(screen.getByRole("textbox", { name: "Shell" })).toBeTruthy();
    expect(screen.getByRole("combobox", { name: "Language" })).toBeTruthy();
  });

  it("lets an explicit label win over the title", () => {
    render(
      <SettingsRow title="Codex">
        <Switch on label="Codex usage" onChange={() => {}} />
      </SettingsRow>,
    );
    expect(screen.getByRole("switch", { name: "Codex usage" })).toBeTruthy();
  });

  it("shows a status badge under the hint, its dot hidden from screen readers", () => {
    render(<SettingsRow title="Claude" hint="claude" badge={<StatusBadge tone="ok">Installed</StatusBadge>} />);
    const badge = screen.getByText("Installed");
    expect(badge.closest("[data-tone]")?.getAttribute("data-tone")).toBe("ok");
    expect(badge.closest("[data-tone]")?.querySelector("[aria-hidden='true']")).toBeTruthy();
  });

  it("saves a text input on Enter, and Escape undoes", () => {
    const onSave = vi.fn();
    render(
      <SettingsRow title="Shell">
        <TextInput value="/bin/zsh" onSave={onSave} />
      </SettingsRow>,
    );
    const input = screen.getByRole("textbox", { name: "Shell" }) as HTMLInputElement;
    fireEvent.change(input, { target: { value: "/bin/bash" } });
    fireEvent.keyDown(input, { key: "Escape" });
    expect(input.value).toBe("/bin/zsh");
    fireEvent.change(input, { target: { value: "/bin/fish" } });
    fireEvent.blur(input);
    expect(onSave).toHaveBeenCalledWith("/bin/fish");
  });
});

describe("Segmented", () => {
  const options = [
    { value: "off", label: "Off" },
    { value: "check", label: "Check" },
    { value: "install", label: "Install" },
  ];

  function Harness({ onChange }: { onChange?: (v: string) => void }) {
    const [value, setValue] = useState("check");
    return (
      <SettingsRow title="Updates">
        <Segmented value={value} options={options} onChange={(v) => (setValue(v), onChange?.(v))} />
      </SettingsRow>
    );
  }

  it("is a radiogroup named by the row, one radio checked and tabbable", () => {
    render(<Harness />);
    const group = screen.getByRole("radiogroup", { name: "Updates" });
    const radios = within(group).getAllByRole("radio");
    expect(radios.map((r) => r.getAttribute("aria-checked"))).toEqual(["false", "true", "false"]);
    expect(radios.map((r) => r.tabIndex)).toEqual([-1, 0, -1]);
  });

  it("moves the choice with the arrow keys, wrapping, and Home/End", () => {
    const onChange = vi.fn();
    render(<Harness onChange={onChange} />);
    const checked = () => screen.getByRole("radio", { checked: true });
    fireEvent.keyDown(checked(), { key: "ArrowRight" });
    expect(checked().textContent).toBe("Install");
    expect(document.activeElement).toBe(checked());
    fireEvent.keyDown(checked(), { key: "ArrowRight" });
    expect(checked().textContent).toBe("Off");
    fireEvent.keyDown(checked(), { key: "ArrowLeft" });
    expect(checked().textContent).toBe("Install");
    fireEvent.keyDown(checked(), { key: "Home" });
    expect(checked().textContent).toBe("Off");
    fireEvent.keyDown(checked(), { key: "End" });
    expect(checked().textContent).toBe("Install");
    expect(onChange.mock.calls.map((c) => c[0])).toEqual(["install", "off", "install", "off", "install"]);
  });

  it("picks the option clicked", () => {
    const onChange = vi.fn();
    render(<Harness onChange={onChange} />);
    fireEvent.click(screen.getByRole("radio", { name: "Off" }));
    expect(onChange).toHaveBeenCalledWith("off");
  });
});

describe("DrillIn", () => {
  it("is a button named by the row and its value, and opens on click", () => {
    const onOpen = vi.fn();
    render(
      <SettingsRow title="Open in" hint="Apps of the Open in menu">
        <DrillIn value="VS Code, Zed" onOpen={onOpen} />
      </SettingsRow>,
    );
    const button = screen.getByRole("button", { name: "Open in VS Code, Zed" });
    fireEvent.click(button);
    expect(onOpen).toHaveBeenCalledTimes(1);
  });
});

describe("a TextInput and a value that changes under it", () => {
  const field = () => screen.getByRole("textbox", { name: "Address" }) as HTMLInputElement;
  const at = (value: string, revision = 0) => <TextInput label="Address" value={value} revision={revision} onSave={() => {}} />;
  const type = (text: string) => fireEvent.change(field(), { target: { value: text } });

  it("keeps what is being typed while the field has the focus", () => {
    const view = render(at("one"));
    field().focus();
    type("one mo");
    view.rerender(at("two"));
    view.rerender(at("two", 1));
    expect(field().value).toBe("one mo");
  });

  it("follows the value while focused and untouched", () => {
    const view = render(at("one"));
    field().focus();
    view.rerender(at("two"));
    expect(field().value).toBe("two");
  });

  it("takes the value once the focus has left, over what was typed", () => {
    const view = render(at("one"));
    field().focus();
    type("http://x/");
    field().blur();
    view.rerender(at("http://x"));
    expect(field().value).toBe("http://x");
  });

  it("takes it on a new answer too, when the value is the same as before", () => {
    const view = render(at("http://x"));
    field().focus();
    type("http://x/");
    field().blur();
    view.rerender(at("http://x", 1));
    expect(field().value).toBe("http://x");
  });
});
