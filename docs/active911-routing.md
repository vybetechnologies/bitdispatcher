# LAS ActiveAlert routing

The live CAD service reads three environment variables at startup. Keep the agency alert address private. Training boards never start this integration.

- `LAS_ACTIVE911_TO` is the unprefixed Active911 alert address.
- `LAS_ACTIVE911_USERS` contains space-separated CAD username and single-member group prefix pairs, for example `"example.one=AB example.two=CD"`.
- `LAS_ACTIVE911_MANAGEMENT` holds the separate Management group prefix for officer emergencies.

Use [Active911 page groups](https://active911.atlassian.net/wiki/spaces/AED/pages/234324202) with restricted membership. Each personal group must have exactly one recipient and no forwarding. Check group membership before changing a CAD username or reassigning devices. Remove a departed member's mapping before reusing an account. Restart CAD after changing the environment.

CAD sends a separate message per matched prefix. Dispatch routing requires both the newly dispatched unit and an uncleared assignment on that call. The active user account must be bound to that unit. A civil assignment requires the exact assigned username and current assigned job. Management receives officer emergencies only through its separate route. The integration skips unmapped accounts and never falls back to the unprefixed address. Duplicate or malformed personal route entries disable personal routing until corrected.

Check the startup log for the personal route count and management status. Check skipped pages and delivery failures in the CAD service log. Email acceptance cannot confirm device delivery. Use a separately authorized test before relying on mobile paging. Keep existing dispatch and emergency procedures in place.
