import { describe, expect, it } from "vitest";
import contract from "../../../internal/state/testdata/event-fields.json";
import { buildFeed, rowText } from "./runFeed";

// The feed reads only the fields the engine writes: internal/state's table of
// each event type's fields (event-fields.json) against every name an entry
// reads off an event's extra.

type Contract = Record<string, { fields: string[]; written: boolean }>;
const table: Contract = contract;

// An entry may read one field only when another says something, so each type is
// built with every field absent, then holding each shape of value.
const VALUES = [undefined, "x", "2026-12-22T15:41:00Z", "finished", "capped", "file_missing", 2, false, true, ["x"]];

function build(type: string, value: unknown) {
  const read = new Set<string>();
  const extra = new Proxy<Record<string, unknown>>({}, {
    get: (_, name) => {
      if (typeof name === "string") read.add(name);
      return value;
    },
  });
  const rows = buildFeed({ events: [{ ts: "2026-12-22T15:41:00Z", task_id: "T", event_type: type, backend: "claude", raw: { extra } }], lines: [], offsetMin: 0 });
  rows.forEach(rowText);
  return { read, rows };
}

/** The names the feed reads off a type's events that the contract does not give it. */
function outside(type: string, from: Contract): string[] {
  const read = new Set(VALUES.flatMap((v) => [...build(type, v).read]));
  return [...read].filter((name) => !from[type].fields.includes(name)).sort();
}

describe("the feed and the engine's event fields", () => {
  it("reads no field the engine does not write", () => {
    // A type no Go code writes and the feed has no entry for is read as any
    // unknown one, by the fallback; only old databases hold it.
    const read = Object.keys(table).filter((type) => table[type].written || "key" in build(type, undefined).rows[0].text);
    const wrong = read.map((type) => [type, outside(type, table)] as const);
    expect(Object.fromEntries(wrong.filter(([, names]) => names.length > 0))).toEqual({});
  });

  it("has an entry of its own for every type that is written", () => {
    const written = Object.keys(table).filter((type) => table[type].written);
    // The fallback shows the type's name as its text; an entry has a message key.
    expect(written.filter((type) => VALUES.some((v) => !("key" in build(type, v).rows[0].text)))).toEqual([]);
  });

  it("reports a field an entry reads that the contract lacks", () => {
    const short = { ...table, success: { ...table.success, fields: table.success.fields.filter((f) => f !== "cost_usd") } };
    expect(outside("success", short)).toEqual(["cost_usd"]);
  });
});
