# Who may do what

Two kinds of holder, three classes of route, and no accounts of our own.

## There are no passwords here

The console is entered with an **Immich administrator account** — the same one you administer the
photo library with. The brain reads the bcrypt hash out of Immich's `user` table over the same
read-only connection as everything else, compares it, and drops it. Nothing is stored, nothing is
written, and there is no second set of credentials to forget or to revoke somebody from.

Consequences worth knowing:

- **Non-administrators are refused and told so.** That is not a typo and retrying will not help, so
  saying it is kinder than a generic failure.
- **An unknown address costs the same as a wrong password** — a decoy comparison runs either way, so
  the endpoint does not answer a question nobody asked it: whether an address has an account here.
- **OAuth-only accounts cannot sign in.** They have no password, and this is a password check.
- **The `password` column is not in the startup schema guard**, on purpose. A missing column there
  would stop the brain starting at all, and a photo frame that will not play because a login feature
  cannot check a password is the tail wagging the dog. It is reported when somebody tries to sign in,
  where it is a sentence rather than a mystery.
- Guessing is rationed per address — ten attempts in a quarter of an hour. bcrypt is most of the
  defence; this is so it cannot be paid in parallel forever.

Sessions last thirty days, live in a cookie, and signing out ends them **on the server**, or it only
means something on the machine somebody has already walked away from.

## Three classes of route

Every route is classified explicitly in `Handler()`. There is no default, because "I forgot to think
about who may call this" is how an authorisation model rots.

| | Who | What |
| --- | --- | --- |
| **open** | anybody | the login form, the pairing handshake, and the documents themselves |
| **frame** | a paired screen, or an administrator | play photographs, report what was shown, act on the widgets somebody put on a frame |
| **admin** | an Immich administrator | everything that changes what the house sees, and everything that reveals the library |

**A page is not a permission.** `/`, `/frame` and their static assets are open to anybody, because
the console cannot draw its own login form if it cannot be loaded. They contain nothing; everything
they then ask for is checked.

**A paired screen is a screen, not an administrator.** It can play and it can nudge a thermostat
that is already on a frame — which stays bounded by the widget allowlist, the model that was here
before this one. It cannot read the settings, list the albums, see the whole library through
`/api/plan`, or let another screen in.

## Letting a screen in

The thing with the screen has no keyboard and the thing with the keyboard is in another room, so
this is the device flow every television app uses to sign into a streaming service.

1. The screen asks (`POST /api/pair/start`) and gets a **code** and a **device code**.
2. It shows the code — eight characters, large enough to read across a room.
3. An administrator opens the console, goes to **Screens**, sees the screen waiting, checks the code
   matches what is on the wall, names it, and approves.
4. The screen polls (`POST /api/pair/poll`) and collects its token.

```
GET  /api/devices                → paired screens, and the ones asking
POST /api/devices/approve        → {code, name}
POST /api/devices/{id}/name      → rename; the name is what history is keyed on
DELETE /api/devices/{id}         → revoke, effective on that screen's next request
```

Details that are load-bearing:

- **The code alphabet has no `O`, `0`, `I`, `1`, `S` or `5` in it.** Every one of those is two
  characters at once when read off a television from a sofa.
- **Case and the dash are decoration.** `ajhm 9jhw` is the same code as `AJHM-9JHW`.
- **Codes last ten minutes.** A code left on a wall is a code somebody can be talked into approving,
  and a screen that has been sitting on a pairing display for an hour was forgotten rather than
  abandoned mid-setup. A screen whose code goes stale asks for another by itself.
- **A token is collected exactly once.** A second poll with the same device code finds nothing,
  because a token that stays collectable is a token somebody else can collect.
- **Approving twice is refused.** It would mint a second token and orphan the first, which is how a
  screen ends up holding a key that stopped working for no reason it can see.
- **The screen's name is a suggestion.** The administrator chooses it, because it is what shared
  playback history is keyed on.

## What a token is worth

Two shapes, because both exist: `Authorization: Bearer` for a native client, and a cookie for a
browser being a photo frame — an `<img>` cannot be given a header, and the player loads its
photographs with one. Deliberately **not** a query parameter: those end up in access logs and
`Referer` headers, and this one lasts for years.

**One screen, one token, whichever renderer is running.** The web player keeps it in the WebView's
cookie jar and the native renderer in the app's preferences, so the Android shell copies it between
them — the page reports it over the bridge when it is let in, and the shell seeds the cookie when it
starts a WebView. Without that, changing renderer would ask for a fresh pairing and leave an
orphaned entry in **Screens** for a television that still works.

Someone holding a device token can watch the library go past and turn the heating up. They cannot
read the settings, enumerate albums, or pair another screen. Revoke it in **Screens** and it stops
on the very next request.

**Tokens are stored as SHA-256 digests, never as themselves.** A copy of the state database sits
next to a photo library on somebody's NAS, and it should not also be a working set of keys. No salt:
these are 256 bits of randomness, so there is no dictionary to build.

## Two things that stopped being taken on trust

A screen used to say which screen it was, in a query parameter. It is now whichever screen the brain
issued its token to. The name is what shared playback history is keyed on, so a screen that could
name itself could read the living room's history and decide what the house had already seen. Same
for who filed a verdict.

## Cookies and TLS

The session and device cookies are `HttpOnly` and `SameSite=Lax`, and **not `Secure`** — this serves
a television on a home network over plain HTTP, and a `Secure` cookie would simply never be sent.

**If you put a TLS terminator in front of this**, that trade goes the other way: set `Secure` on both
cookies. It is one flag in `setCookie` in `brain/internal/httpapi/access.go`, and this paragraph is
here because that is where somebody doing it will not be looking.

## What is deliberately not here

- **No bootstrap window.** The brain is locked from its first start. An existing television shows a
  code and one approval fixes it; a grace period would be a hole open for exactly as long as
  somebody was slow.
- **No accounts, no password reset, no roles.** Immich has all of those and is where they belong.
- **No rate limit on pairing.** Starting a pairing costs a row and ten minutes, and it gets nobody
  anywhere without somebody approving the code.
