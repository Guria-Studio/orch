import { addMessages } from ".";
import * as packages from "./parts/packages";

// The Delivery view's messages load with the Quality page's chunk, not with the
// main entry (scripts/chunk-budget.mjs). Import this from a module that shows
// them.
addMessages(packages);
