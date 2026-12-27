import { addMessages } from ".";
import * as perms from "./parts/perms";

// The permission cards' messages load with their chunks, not with the main
// entry (scripts/chunk-budget.mjs). Import this from a module that shows them.
addMessages(perms);
