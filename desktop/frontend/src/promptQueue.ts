// Follow-ups typed while a turn runs: queued, sent one per turn as each turn
// ends, in order. Stop pauses the queue (it keeps its messages) until the
// person presses "Send next".
import { pruneMentions } from "./composer";

// An image attached to a message: its data base64, never stored anywhere.
export type Img = { id: string; name: string; mimeType: string; data: string; size: number };

export type Queued = { id: string; text: string; mentions: string[]; images: Img[] };

export type QueueState = { items: Queued[]; paused: boolean; error?: string }; // error: why the last send failed

export type QueueAction =
  | { type: "enqueue"; item: Queued }
  | { type: "edit"; id: string; text: string }
  | { type: "remove"; id: string }
  | { type: "move"; id: string; to: number }
  | { type: "dequeue" } // the head is being sent
  | { type: "requeue"; item: Queued; error?: string } // it failed to go: back first, paused
  | { type: "pause" }
  | { type: "resume" };

export const emptyQueue: QueueState = { items: [], paused: false };

// An empty queue is never paused: a Stop must not hold back what is queued
// in a later turn.
const settle = (s: QueueState): QueueState => (s.items.length ? s : emptyQueue);

export function queueReducer(s: QueueState, a: QueueAction): QueueState {
  switch (a.type) {
    case "enqueue":
      return { ...s, items: [...s.items, a.item] };
    case "edit":
      return { ...s, items: s.items.map((i) => (i.id === a.id ? { ...i, text: a.text, mentions: pruneMentions(a.text, i.mentions) } : i)) };
    case "remove": {
      if (!s.items.some((i) => i.id === a.id)) return s;
      return settle({ ...s, items: s.items.filter((i) => i.id !== a.id) });
    }
    case "move": {
      const from = s.items.findIndex((i) => i.id === a.id);
      if (from < 0) return s;
      const items = [...s.items];
      const [it] = items.splice(from, 1);
      items.splice(Math.max(0, Math.min(items.length, a.to)), 0, it);
      return { ...s, items };
    }
    case "dequeue":
      return settle({ ...s, items: s.items.slice(1) });
    case "requeue":
      return a.error ? { items: [a.item, ...s.items], paused: true, error: a.error } : { items: [a.item, ...s.items], paused: true };
    case "pause":
      return s.items.length ? { ...s, paused: true } : s;
    case "resume":
      return { items: s.items, paused: false };
  }
}

// The message to send now: the head, when no turn runs and the queue is not
// paused.
export function nextToSend(s: QueueState, busy: boolean): Queued | null {
  return !busy && !s.paused ? (s.items[0] ?? null) : null;
}
