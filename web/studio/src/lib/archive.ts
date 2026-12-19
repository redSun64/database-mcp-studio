export async function downloadWorkspace(tenant: string, version?: number) {
  const path = version ? "deployments/" + version + "/archive" : "draft?archive=true";
  const res = await fetch("/api/v1/workspaces/" + encodeURIComponent(tenant) + "/" + path, { cache: "no-store" });
  if (!res.ok) throw Error((await res.json()).error || res.statusText);
  const link = document.createElement("a");
  link.href = URL.createObjectURL(await res.blob());
  link.download = tenant + (version ? "-v" + version : "-draft") + ".zip";
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 1000);
}
