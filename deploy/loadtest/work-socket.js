// Live delivery with VUS idle sockets (TMS-89). See work-realtime.js.
import { reader as session, realtimeOptions } from "./work-realtime.js";

export { setup, writer } from "./work-realtime.js";

export const options = realtimeOptions();

export function reader(data) {
  session(data);
}
