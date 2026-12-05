/**
 * The line under the sign-in form for household members (item 98). It
 * names only the media servers that are connected for sign-in, and says
 * what to do: on the owner's install only Plex is, and the page named
 * Jellyfin too.
 */
export function householdLine(servers: { plex: boolean; jellyfin: boolean }): string {
  if (servers.plex && servers.jellyfin)
    return 'Household members: use the Plex or Jellyfin account you watch with.'
  if (servers.plex) return 'Household members: use the Plex account you watch with.'
  if (servers.jellyfin) return 'Household members: use the Jellyfin account you watch with.'
  return 'Household members sign in with the account the owner made for them.'
}
