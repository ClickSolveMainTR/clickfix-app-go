import { createCollabServer, draftsApi } from "./server.mjs";

const secret = process.env.COLLAB_SECRET;
const port = Number(process.env.COLLAB_PORT ?? 1234);

if (secret) {
  const url = process.env.API_URL ?? "http://127.0.0.1:8080/v1";
  await createCollabServer({ api: draftsApi({ url, secret }), port }).listen();
  console.log(`collab: listening on ${port}`);
} else {
  // Live editing is optional: without a secret the container stays up and idle.
  console.log("collab: COLLAB_SECRET not set; live editing is off");
  const idle = setInterval(() => {}, 2 ** 31 - 1);
  for (const signal of ["SIGINT", "SIGTERM"]) {
    process.on(signal, () => clearInterval(idle));
  }
}
