# LAS CAD outbound mail

LAS25 uses the LAS website's Resend account and verified sender. On Linode the service reads LAS_RESEND_API_KEY and LAS_MAIL_FROM from /etc/las-cad/resend.env through /etc/systemd/system/las-cad.service.d/mail.conf. Keep the file root-only (0600). If the website rotates its key, update this file and restart las-cad. Include these settings in any future deployment. They are outside the CAD data directory. The website and CAD share the provider quota.

In Admin → Users and positions, enter the account owner's email. Check the address carefully because it receives password recovery codes. Clear it to disable email recovery for that account. Security notifications cover sign-in, account saves, authenticator resets and password recovery. The optional operations checkbox applies to active supervisors and administrators. It covers new calls, dispatch, closures, emergencies and acknowledgments, BOLO updates and cancellations, report status and certification, citation issue and void, and recorded payments. These emails direct staff to CAD. They omit subject details and incident text.

Use Email on an issued citation to send a copy and public access code to a specific recipient. Check the recipient before sending. Resend takes precedence over the existing email paging gateway for this action. Training does not send mail. Stripe checkout requires its own configuration.

Recovery uses the username and a single-use emailed code, valid for ten minutes with five attempts. A server restart invalidates outstanding codes. A completed reset ends the user's prior sessions. The LAS password-only policy preserves enrolled secrets for future policy changes.

Automatic alerts are best effort. The queue is in memory and a restart or provider rejection can lose a notification. CAD remains the system of record. Check the las-cad systemd journal for delivery errors and the Resend dashboard for delivery status. Avoid sending real case details when testing.
