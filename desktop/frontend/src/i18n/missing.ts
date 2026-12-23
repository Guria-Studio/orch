import { addMessages } from ".";
import * as missing from "./parts/missing";

// These messages load with MissingFolder's chunk, not with the main entry
// (scripts/chunk-budget.mjs), as the run feed's do.
addMessages(missing);
