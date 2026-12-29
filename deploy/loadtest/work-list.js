// Work management lists: projects, tasks, a task and its comments, channel
// messages, requests (TMS-89).
import { options as baseOptions } from "./lib.js";
import { LIST_THRESHOLDS, browse, signIn, think, vuUser } from "./work-lib.js";

export const options = baseOptions(LIST_THRESHOLDS);

let me;

export default function () {
  me = me || signIn(vuUser());
  browse(me);
  think();
}
