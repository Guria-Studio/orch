import { addMessages } from ".";
import * as personal from "./parts/personal";

// Settings > Review and hooks: its messages load with Settings' chunk, not
// with the main entry (scripts/chunk-budget.mjs).
addMessages(personal);
