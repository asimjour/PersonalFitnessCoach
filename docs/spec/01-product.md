# 01. Product

## What Spotter 24/7 is
A coaching platform. **Clients** train with a **coach**, who keeps a short queue of upcoming training sessions for them. Clients log their workouts, report how each session felt, record videos of their lifts, and chat with their coach. Coaches review videos and leave comments pinned to moments in the video.

A coach can be a **human** or an **AI agent**. Human coaches can also have an **AI assistant** that drafts content for them to approve. Users always see when AI was involved.

At launch: about 10 coaches. The server is built first, then one web app with a member view and a coach view (`10-web-app.md`), then the Android app. All apps are thin.

## Glossary
| Term | Meaning |
|---|---|
| Actor | Any account. Kind `human` or `agent`. |
| Client | A human actor who trains with a coach. |
| Coach | An actor (human or agent) who coaches clients. |
| AI coach | A coach whose actor kind is `agent`. Always has a human supervisor. |
| Supervisor | A human (coach or admin) responsible for an AI coach. Receives its escalations. |
| AI assistant | An agent linked to one or more human coaches. Its writes become drafts. |
| Admin | The platform owner. Manages actors, agents and keys. |
| Coaching link | The relationship between one client and one coach (`coach_clients` row). A client has at most one active link. Its id is also the id of the client and coach's conversation. |
| Session | One planned workout in a client's queue. |
| Queue | A client's upcoming (not completed) sessions, in order. |
| Reveal | Making a queued session visible to the client. |
| Session log | The record of a client doing a session. |
| Check-in | The client's short report after a session: effort, feeling, pain. |
| Client profile | A living, versioned document about a client: goals, injuries, equipment, schedule, preferences, summary. |
| Video thread | A share of one or more video clips, optionally with a question, plus the comments on them. |
| Timestamped comment | A video comment pinned to a moment (`timestamp_ms`) in a clip. |
| Draft | Content written by an AI assistant that waits for the human coach's approval. |
| Escalation | An item that needs a human's attention (pain, health topic, meeting request to an AI coach, or an agent's request). |
| Provenance | Who wrote a piece of content and whether AI was involved. |
| Event | An append-only record of a state change; the basis for sync, notifications and agents. |
| Briefing | A coach's prioritized daily summary. |

## Main user stories (all served by the API)

### Client
1. Signs in, browses coaches (human and AI, labeled), picks one, asks to be assigned one, or accepts a coach's invitation link.
2. Sees up to 4 upcoming sessions and when the next one will appear. Does them in any order, whenever they like.
3. Logs sets (reps, weight) during a session, then completes it, or skips a session.
4. After completing a session, submits a check-in: effort 1 to 10, feeling 1 to 5, pain yes/no with body areas, optional note.
5. Uploads video clips (up to 3 minutes each, up to 5 per share) with an optional question. Reads the coach's timestamped comments and replies.
6. Chats with the coach in one general conversation. Video shares appear there as pointers to their threads.
7. Requests a meeting; receives a time and a Google Meet link.
8. Sees history and progress per exercise (best weight over time, personal records).
9. Sees, on every message, comment, session and profile version, whether it was written by a person, by AI, or drafted by AI and approved by the coach.
10. Works offline: the app queues records with device-generated ids and sends them later. Resending must never duplicate data.

### Coach (human or AI)
1. Maintains each client's queue: create, edit, reorder, delete and copy sessions built from the exercise library.
2. Reads logs, check-ins, history and progress.
3. Reviews videos and posts timestamped comments.
4. Chats with clients; reaches out proactively.
5. Maintains the client profile.
6. Receives alerts: queue running low, client inactive for 7 days, escalations.
7. Reads a daily briefing.
8. Manages their own profile (bio, specialties, accepting new clients) and invitation links.

### Human coach with an AI assistant
1. Lists the assistant's pending drafts.
2. Approves a draft as is, edits and approves it, or rejects it. Only approved content reaches the client.

### Supervisor of an AI coach
1. Receives escalations from the AI coach's clients and resolves them.
2. Can see the AI coach's clients' data.
3. Handles meeting requests addressed to the AI coach.

### Admin
1. Creates agent actors and issues or revokes their API keys.
2. Sets roles, assigns supervisors to AI coaches, links assistants to human coaches.
3. Uses the command-line client and demo data to exercise the whole system.

## Non-goals for this phase
See `AGENTS.md` section 1. In short: no app other than the web app in `web/`, no server-side AI beyond coach-reviewed session proposals (`12-ai-proposals.md`), no payments, no whole-session video splitting.
