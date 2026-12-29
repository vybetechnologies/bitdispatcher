# LAS electronic citations

CAD's Citations button, MDT's Citations button, and Admin → Electronic citations share the same citation system. Person profiles show issued, paid and void citation history. Windows remains MDT-only and opens printable copies in a dedicated native print window.

## Administrator offense catalog

Before issuance, an administrator must configure offenses in Admin → Electronic citations → Administrator offense catalog. No offenses or fines are invented or preloaded. Each offense has an immutable code and authority type, description, fixed amount in USD, active state, and revision. Set the amount to zero for a no-fine notice. Disable an offense rather than deleting its history.

Officers first select LAS property/contract, client-authorized, or government-delegated authority. Only active offenses for that authority are selectable. Officers cannot create offenses, edit descriptions, set amounts, or waive catalog fines. Both draft saving and issuance validate the catalog on the server, including direct API requests. A changed or disabled catalog entry prevents a stale draft from being issued until corrected. Changes never alter previously issued citations.

Each citation requires an existing local person, authority reference, occurrence date/time, location and 1–10 approved offenses. Officers may optionally link their assigned incident and vehicle plate, add notes, and specify a due date for a fine. Issued citations are immutable; supervisors/admins may void an unpaid citation with a reason. Square must confirm cancellation of any active link before voiding. Paid citations are retained; refunds are handled in Square.

## Copies and public portal

Printable copies use a LAS-branded Letter layout and include the citation number and access code. Email copies use the existing Admin → Integrations email gateway; without one, direct email is disabled. Citation creation and issuance require an online connection. Person history included in the protected Windows record download remains available offline.

https://citations.lakesareasecurity.com requires the exact citation number and access code. It exposes citation-specific information, not person-record search, DOB, license, SSN, or a residential-address field. The public site can print its copy and, when configured, pay an unpaid fine. No-fine notices have no payment action. Cloudflare Worker configuration lives in deploy/citations and proxies only the public API and static assets, stripping CAD session credentials.

## Square setup

In the LAS Square Developer Console application, use Production. Add a webhook subscription for payment.created and payment.updated using exactly https://cad.lakesareasecurity.com/api/public/citations/square-webhook with no trailing slash. The public portal stays at citations.lakesareasecurity.com.

Open Admin → Electronic citations → Square payment setup. Enter the production access token, active USD location ID and webhook signature key directly in CAD. Saving verifies the location and enables production payments. Confirm signed webhook delivery separately in Square. Never paste credentials in chat. The server stores them in citation-square.json, with owner-only permissions.

The server creates one hosted link using the issued amount. Only a matching completed Square payment can settle the citation. A retry checks the order and reconciles payments if a notification was missed. A browser redirect cannot settle a fine. No card data passes through CAD.
