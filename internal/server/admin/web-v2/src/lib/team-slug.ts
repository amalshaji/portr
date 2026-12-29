/** The address the server is going to make from a team name. */
export const slugFromName = (name: string) =>
  name
    .toLowerCase()
    .replace(/ /g, "-")
    .replace(/[^a-z0-9-]+/g, "")
    .replace(/-+/g, "-")
    .replace(/^-|-$/g, "")
