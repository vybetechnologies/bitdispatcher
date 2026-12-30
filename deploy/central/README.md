# Central Dispatch operations

Central is the private security desk for LAS. Its telephone name is Central Dispatch. On Zello, address it as Central. The code reference in internal/api/central_codes.json contains all 97 entries supplied by LAS. Unknown codes and low-confidence requests must be repeated. A reference entry does not by itself authorize a CAD command.

## Initial setup and acceptance

1. Central uses assistant.mjs and a separate inbound CAD bearer credential. Keep LAS_VAPI_KEY, LAS_VAPI_PHONE_ID and LAS_VAPI_LINE in the CAD systemd EnvironmentFile /etc/las-cad/central-vapi.env (0600). Keep the number-level fallback for outages only. For inbound requests, screen_officer checks a full name, unit or supervisor role against available patrol users with verified duty numbers. The transfer-destination-request webhook rechecks eligibility and returns a one-use warm transfer plan. If the officer does not accept, take a message. Verify acceptance, refusal and voicemail on the live provider before relying on screened transfers.
2. Create a dedicated non-admin Central account in Zello Work. Confirm that the channel supports transcription and private directed messages. Store ZELLO_NETWORK (network slug), ZELLO_CHANNEL, ZELLO_USERNAME and ZELLO_PASSWORD as systemd EnvironmentFile variables in /etc/las-cad/zello.env, root only, mode 0600. The separate /etc/las-cad/central-radio.env contains just LAS_CENTRAL_RADIO. Never copy the CAD mail or Vapi credentials to the bridge. Use Python 3.12 with python3-websockets, espeak-ng and libopus0. The current resampler uses audioop and needs replacement before upgrading to Python 3.13.
3. In CAD Admin → Integrations → Central Dispatch, enter the exact channel and map each Zello login to its CAD username. Each must have a bound MDT unit. Enter only sites and units authorized for routine property checks. Address matching ignores case and repeated spaces but requires complete matching text. Save in simulation. Start las-central.service on Linode after credentials are provisioned. Confirm that the radio shows connected.
4. On a test channel with mapped radios, say “Central, ten two.” Refresh status and verify the unit, code and interpretation. Confirm that an unmapped sender, wrong claimed call sign and unrelated channel cannot cause a change. Verify private delivery, actual address read-back, Zello outage behavior, supervisor coverage, duplicate callbacks and the carrier's independent failure routing before operational use. A connected socket does not prove audible delivery. Live enablement requires recent recognized speech and a fresh radio heartbeat. Verify management notifications independently.
5. Only after acceptance, enable live mode and assign the tested incoming line. The live assistant can initiate a single-unit routine PATROL assignment when confirmed safe, address-matched or postal-area checked, and recommended by CAD. Other calls require staff. Emergency callers should contact public 911 directly. No automatic public emergency transfer is configured. Do not rely on voice recognition as the only way to summon help.
6. To stop CAD automation, select Stop Central. Separately divert the incoming line to staff and stop las-central.service. Stop Central does not hang up existing calls or change carrier forwarding.

## Radio examples

- “Central, twelve Alpha one nine zero one, ten seventy seven” records en route only for the authenticated assigned unit. 10-04 acknowledges and 10-97 records arrival.
- “Central, ten ninety one at [address]” starts a security detail. 10-88 and 10-98 log the walkthrough without closing the detail. 10-08 ends the single-unit Central detail.
- “Central, ten ninety two at [address]” logs and closes a patrol hit while staying available. A standalone 10-88 needs a location. 10-98 completes a qualifying single-unit Central patrol.
- 10-07, 10-08 and 10-10 handle unassigned status. 10-99 records a status check. 10-36 returns Central time. 10-09 repeats recent traffic and 10-68 checks for an assignment.
- 10-31 and 10-57 raise the existing CAD emergency alarm. 10-45, 10-55 and 10-90 notify opted-in supervisors for follow-up. Backup is not guaranteed. Other recognized codes without a permitted action request supervisor review. No criminal database queries or public emergency services are initiated.
- Zello directs routine assignment announcements to the mapped username. The message instructs the officer to check CAD. Unacknowledged dispatches trigger supervisor review after 90 seconds during polling. Keep Active911, emergency buttons and supervisor checks active independently.

## Verification

Run Go tests in internal/api and internal/cad. Run CENTRAL_AUDIO_TEST=1 python3 -B -m unittest from the bridge directory on Linux for simulated radio traffic and real Opus generation. The bridge does not store recorded radio audio. Provider retention and phone carrier policies must be verified separately.

## LAS Dispatch records checks

Mapped administrators with field access may run person and plate checks without an active incident. Other officers need an active assignment. Other channel members can hear your transmission. Central targets its reply to the requesting Zello username on the same channel.
Say “Central run North Dakota plate Alpha Bravo one two” or “Central run person Jane Doe DOB 1980-02-03”.
Plate checks accept ND and MN. For voice birth dates, say eight digits in month, day, year order.
Listen to the prompt, then say “confirm check” within 60 seconds or “Central cancel”.
Use Load Central check in MDT records within two minutes. The unit and assignment must stay the same. Unassigned checks require current administrator access and are audited as admin-unassigned.
Voice results use local MDT filters, active LAS BOLOs and recorded warrant statuses. Loading the confirmed person in MDT also starts the existing FBI public notice search. No live government warrant database is queried.
A records notice can include an informational tag. Verify details in MDT. No match does not establish clearance.
Shadow mode suppresses searches and operational replies. A mapped radio check (10-02) receives a private simulation acknowledgement. Test channel reception with “Central ten two” before live use.

Local speech uses Piper 2023.11.14-2 at /opt/las-voice/piper/piper and the rhasspy/piper-voices en_US-ljspeech-medium.onnx model with matching .onnx.json in /opt/las-voice. Keep eSpeak NG installed for backup. During simulation, a direct stream from admin or dylan.sebesta can receive a fixed audio receipt without transcription. This never authorizes CAD commands.

Local preview uses the Linux x86_64 vosk 0.3.45 wheel's vosk/libvosk.so and
vosk-model-small-en-us-0.15 unpacked under /opt/las-voice. Include listen.py when installing.
Both modes decode short radio streams from admin and dylan.sebesta in memory. A high-confidence local channel radio check goes through CAD for mapping verification. The preview
reads back the recognized code privately and never submits it as an operational command.
A missing, partial or inconsistent provider transcript cannot authorize an operational change.
A radio check verifies connectivity only. Mapped local audio can propose a status change. Uncertain or unaddressed commands need confirmation within 30 seconds. Tone and pace can prompt a question and never establish safety.

Admin > Integrations > Central Dispatch controls check intervals in minutes and temporary overrides. These start disabled. A due check goes to the mapped radio. Reply Central ten ninety nine, or answer I am okay and confirm status when prompted. A status change or check resets the interval. Central waits one minute after each completed transmission. After three unanswered checks and a final minute it raises a CAD emergency, creates a Priority One call, assigns available same-agency security units including supervisors, and announces the emergency on the dispatch channel. The bridge must report each completed transmission. This does not prove the officer heard it. A lost connection can delay retries or announcements. The final timer runs in CAD.

Administrators can initiate outbound calls. Inbound callers can request screened connections. Save a verified officer phone first. Requested callbacks require a matched incoming number and expire after 24 hours. A submission confirms provider acceptance only. Verify uncertain results in Vapi before retrying.

## Dispatcher requests
“Central my status” and “Central my assignment” can read the mapped officer's current CAD data even in simulation.
No other unit can be selected by voice. Live-only updates use “Central add note …” or “Central close routine call”,
then “Central confirm update” within 45 seconds. “Central cancel update” drops the pending action.
A change to the call revision or assignment invalidates the request. Routine closure is limited to single-unit
on-scene SITE or PATROL calls of priority 4 or lower urgency without modifiers, reports, people, vehicles or priority notes.
A saved site limits assignment to its eligible units. Other routine patrol calls require a caller-confirmed numbered street, city, state, ZIP and callback. Central checks postal locality and CAD availability. Unplotted locations have no distance ranking.

On LAS Dispatch, “Central my status” also returns a private unit status. “Central my assignment” works on the same channel. Use Admin → Integrations → Central Dispatch → Approved patrol sites to enter verified coordinates and select eligible radio-mapped patrol units.

## Local records by radio
Say “Central run person” for instructions. After the prompt, the same officer has 45 seconds to reply in the same conversation with the full name and birth date, without repeating “Central”. For example, “Jane Doe, February third nineteen eighty” or “Jane Doe, zero two zero three one nine eight zero”. Repeat both details if recognition fails. Begin a new request with “Central”. Speak “Central run person Jane Doe date of birth zero two zero three one nine eight zero” or “Central run North Dakota plate Alpha Bravo Charlie one two three”. For spelling corrections type “Central run person Jane Doe DOB 1980-02-03” or “Central run plate ND ABC123”. Verify the read-back and say “confirm check” within 60 seconds. Reply “Central cancel check” for an incorrect read-back. Confirm in the same conversation, from the same mapped login. No person lookup runs until confirmation.

The postal locality list is derived from the zipcodes 1.3.0 dataset on PyPI. It includes active standard ZIPs categorized as North Dakota or Clay County, Minnesota. Postal areas can cross county lines. They do not verify a street address or exact service boundary. Verify the route before travel.

## Officer emergency

In live mode use the MDT emergency button or send PANIC by Zello text to Central or LAS Dispatch. Voice example on LAS Dispatch is “Central, panic.” The native Zello emergency button is separate and has no documented Channel API emergency event. Voice recognition and radio delivery can fail. Use your alternate emergency procedure if CAD receipt is unconfirmed. This does not contact 911.

CAD keeps the emergency open for explicit acknowledgment. Management paging follows existing ActiveAlert configuration. Central sends directed alerts to other on-duty mapped security radios and reminds them after a minute if still open. Offline MDT events require connectivity to reach CAD. Use simulation or isolated fixtures for testing.

## Civil dispatch

Create a Process server in Users & positions. In Central Dispatch, save their exact Zello login under Process servers and enroll them on LAS Dispatch in Zello Work. Keep officer radio mappings separate. Civil radios cannot issue security commands. Use Civil in the dispatch toolbar to review shifts and check-ins, send messages and assign waiting jobs. Management receives ActiveAlert notifications for paid intake and civil safety events. Personal assignment pages require the recipient's existing ActiveAlert mapping.

Central maps 10-8 to Available, 10-7 to Off Duty, and en route or on scene to Serving with an accepted job. Ask for status or assignment counts. Use the Civil Service workspace for acceptance, attempts and completion. Backup and panic create civil safety alerts. They do not call public emergency services.

For a person check use the Civil Service workspace or contact Central privately. A shared channel transmission is audible to other members. Radio searches require one accepted assignment or an active check-in that disambiguates multiple accepted jobs. Confirm the job and purpose. The reply gives a possible match count and safety reminder only.
