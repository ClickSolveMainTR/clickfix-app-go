// Cmd+K search over the work indexes (TMS-89). Needs search-reindex.
import { options as baseOptions } from "./lib.js";
import { SEARCH_THRESHOLDS, search, signIn, think, vuUser } from "./work-lib.js";

export const options = baseOptions(SEARCH_THRESHOLDS);

let me;

export default function () {
  me = me || signIn(vuUser());
  search(me);
  think();
}
