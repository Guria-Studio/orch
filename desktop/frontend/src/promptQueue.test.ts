import { describe, expect, it } from "vitest";
import { emptyQueue, nextToSend, queueReducer, type Queued, type QueueState } from "./promptQueue";

const item = (id: string, text = id): Queued => ({ id, text, mentions: [], images: [] });
const run = (s: QueueState, ...actions: Parameters<typeof queueReducer>[1][]) => actions.reduce(queueReducer, s);

describe("queueReducer", () => {
  it("enqueues in order, keeping mentions and images", () => {
    const withAttachments: Queued = { id: "a", text: "see @x.go", mentions: ["x.go"], images: [{ id: "i", name: "s.png", mimeType: "image/png", data: "AAAA", size: 3 }] };
    const s = run(emptyQueue, { type: "enqueue", item: withAttachments }, { type: "enqueue", item: item("b") });
    expect(s.items.map((i) => i.id)).toEqual(["a", "b"]);
    expect(s.items[0]).toEqual(withAttachments);
  });

  it("edits a queued message's text and forgets the mentions it lost", () => {
    const s = run(emptyQueue, { type: "enqueue", item: { ...item("a", "see @x.go and @y.go"), mentions: ["x.go", "y.go"] } }, { type: "edit", id: "a", text: "see @y.go" });
    expect(s.items[0]).toMatchObject({ text: "see @y.go", mentions: ["y.go"] });
  });

  it("deletes and reorders", () => {
    let s = run(emptyQueue, ...["a", "b", "c"].map((id) => ({ type: "enqueue" as const, item: item(id) })));
    s = queueReducer(s, { type: "move", id: "c", to: 0 });
    expect(s.items.map((i) => i.id)).toEqual(["c", "a", "b"]);
    s = queueReducer(s, { type: "move", id: "c", to: 9 }); // clamped
    expect(s.items.map((i) => i.id)).toEqual(["a", "b", "c"]);
    s = queueReducer(s, { type: "move", id: "a", to: -1 });
    expect(s.items.map((i) => i.id)).toEqual(["a", "b", "c"]);
    s = queueReducer(s, { type: "remove", id: "b" });
    expect(s.items.map((i) => i.id)).toEqual(["a", "c"]);
    expect(queueReducer(s, { type: "remove", id: "zz" })).toBe(s);
  });

  it("sends one per turn end, in order", () => {
    let s = run(emptyQueue, { type: "enqueue", item: item("a") }, { type: "enqueue", item: item("b") });
    expect(nextToSend(s, true)).toBeNull(); // a turn is running
    expect(nextToSend(s, false)?.id).toBe("a"); // it ended
    s = queueReducer(s, { type: "dequeue" });
    expect(s.items.map((i) => i.id)).toEqual(["b"]);
    expect(nextToSend(s, true)).toBeNull(); // a is running now
    expect(nextToSend(emptyQueue, false)).toBeNull();
  });

  it("pauses after Stop, keeping the queue, until Send next", () => {
    let s = run(emptyQueue, { type: "enqueue", item: item("a") }, { type: "pause" });
    expect(s.items).toHaveLength(1);
    expect(nextToSend(s, false)).toBeNull();
    s = queueReducer(s, { type: "resume" });
    expect(nextToSend(s, false)?.id).toBe("a");
  });

  it("puts a message that failed to go back first, and pauses", () => {
    let s = run(emptyQueue, { type: "enqueue", item: item("a") }, { type: "enqueue", item: item("b") }, { type: "dequeue" });
    s = queueReducer(s, { type: "requeue", item: item("a"), error: "agent gone" });
    expect(s.items.map((i) => i.id)).toEqual(["a", "b"]);
    expect(s.paused).toBe(true);
    expect(s.error).toBe("agent gone"); // shown on the queue until Send next
    expect(queueReducer(s, { type: "resume" }).error).toBeUndefined();
  });

  it("unpauses by itself once the queue is empty", () => {
    const s = run(emptyQueue, { type: "enqueue", item: item("a") }, { type: "pause" }, { type: "remove", id: "a" });
    expect(s).toEqual(emptyQueue);
  });
});
