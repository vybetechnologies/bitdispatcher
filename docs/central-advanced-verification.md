# Central field verification

This build is for controlled evaluation. No live field checks have been recorded here. Existing panic controls and entry timers remain the operational path. A typed phrase rehearsal cannot request assistance.

## Evaluation setup

Use an isolated CAD data directory and a test channel with two mapped field accounts, one civil-only account and a supervisor. Use synthetic calls without real names or contact details. Keep production paging, telephony and partner endpoints disconnected. Record the build, UTC time, test incident numbers, actual result and reviewer for each check. Stop on any disclosure across roles or calls.

## P1 · Incident picture

1. Assign the two officers to different calls. Add separate notes, GPS, hazards and radio updates. Ask “Central, give me the picture” on each radio. Confirm that only the requesting officer hears their assigned briefing. Confirm that private notes, exact callback numbers and the other call's narrative stay out of speech.
2. Change an assignment during a request. Confirm stale requests cannot expose the old call. Check the timeline for the prepared briefing. A prepared briefing does not prove radio delivery.
3. Check a missing location, stale GPS and unavailable weather. Regional alerts must not be described as confirmed at the incident address.
4. In the console open **Picture & radio log** and compare the board with CAD. Check that a pending note can still be confirmed after a briefing.

## P2 · Rehearsal only

Use dummy phrases under MDT **Voice settings**. Verify normalization, replacement, wrong input and account isolation. Do not use operational phrases or speak them over the radio. The application stores a salted verifier. Live phrase detection and silent response are disabled. Fast speech with loud peaks is a review cue, not a determination of distress.

## P3 · Separate incidents

Create a pair with a matching callback and a second pair within 250 metres. Confirm a match alone does not create a link. Have a supervisor link the pair and verify both timelines after restart. Check directed notifications, unlink from the opposite incident and verify that subsequent urgent notices stop. Never merge original evidence.

## P4 · Concurrent calls

Create two equal priorities with different creation times plus a newer Priority One. Check priority then oldest-first ordering. Verify that each timeline remains independent. Automatic traffic holds, caller queues and unit reassignment are outside this build.

## Further release gates

- P5 through P8 require consent and enrollment controls for voice verification, tests with conflicting descriptions, premise access checks and labeled acoustic evaluation data.
- P9 through P11 require a test phone line for open-line, keypad, location-unavailable and caller-support scenarios.
- P12 through P14 require supervisor override tests, configured command contacts and approved partner protocols before any outside call.
- P15 through P17 require relay and bilingual verification, shift and coverage data, and approval controls for overtime.
- Verify service failures and recovery independently. The existing outage fallback remains separate from a future staffed command contact.
