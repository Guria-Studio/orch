import { addMessages } from ".";
import * as integration from "./parts/integration";

// The work branch in Quality > Delivery: its messages load with that chunk,
// not with the main entry (scripts/chunk-budget.mjs).
addMessages(integration);
