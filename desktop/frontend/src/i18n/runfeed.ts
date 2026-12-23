import { addMessages } from ".";
import * as runfeed from "./parts/runfeed";

// The run feed's messages load with the run panel's chunk, not with the main
// entry (scripts/chunk-budget.mjs). Import this from a module that shows them.
addMessages(runfeed);
