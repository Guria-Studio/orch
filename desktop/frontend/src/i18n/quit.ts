import * as quit from "./parts/quit";
import { addMessages } from ".";

// The quit question's messages (parts/quit.ts) join the dictionaries when its
// dialog, the only one to use them, loads.
addMessages(quit);
