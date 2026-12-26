import { addMessages } from ".";
import * as openModels from "./parts/openModels";

// The open models' messages load with their panel, not with the main entry
// (scripts/chunk-budget.mjs). Import this from a module that shows them.
addMessages(openModels);
