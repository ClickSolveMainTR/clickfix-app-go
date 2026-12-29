// The main run of TMS-89: VUS people with an open socket who also browse the
// work lists and search, while a few writers post and move tasks.
import { LIST_THRESHOLDS, SEARCH_THRESHOLDS } from "./work-lib.js";
import { reader as session, realtimeOptions } from "./work-realtime.js";

export { setup, writer } from "./work-realtime.js";

export const options = realtimeOptions(Object.assign({}, LIST_THRESHOLDS, SEARCH_THRESHOLDS));

export function reader(data) {
  session(data, { active: true });
}
