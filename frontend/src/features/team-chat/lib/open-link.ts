import { apiConfig } from "@/config/api";

/** Opens a file through its short-lived link. */
export async function openSignedFile(getLink: () => Promise<{ url: string }>) {
  // The tab opens inside the click: after an await it counts as a popup.
  const tab = window.open("about:blank", "_blank");
  if (tab) tab.opener = null;
  try {
    const url = `${apiConfig.baseUrl}${(await getLink()).url}`;
    if (tab) tab.location.href = url;
    else window.open(url, "_blank", "noopener");
  } catch (error) {
    tab?.close();
    throw error;
  }
}
