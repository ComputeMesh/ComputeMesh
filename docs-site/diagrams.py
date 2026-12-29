#!/usr/bin/env python3
"""Draws the documentation's diagrams. Run: python3 docs-site/diagrams.py"""
import html
import pathlib

OUT = pathlib.Path(__file__).parent / "public"
W = 1120
BLUE, TEAL, SLATE, NAVY, RED = "#1257d6", "#0b7a75", "#475569", "#0f2a4a", "#b42318"
INK, MUTED, LINE = "#0f172a", "#526077", "#cbd5e1"
FONT = "Inter,-apple-system,'Segoe UI',Helvetica,Arial,sans-serif"

# Line icons on a 24 by 24 grid, drawn for this project.
ICONS = {
    "window": "M3 5h18v14H3zM3 9h18M6 7h.01M8.500 7h.01",
    "terminal": "M3 5h18v14H3zM7 9l3 3-3 3M12.500 15H17",
    "plug": "M9 3v5M15 3v5M6 8h12v3a6 6 0 0 1-12 0zM12 17v4",
    "bucket": "M4 6c0-1.700 3.600-3 8-3s8 1.300 8 3-3.600 3-8 3-8-1.300-8-3zM4 6l2 13c.3 1.200 3 2 6 2s5.700-.8 6-2l2-13",
    "api": "M8 8l-4 4 4 4M16 8l4 4-4 4M13.500 5l-3 14",
    "schedule": "M4 6h10M4 12h16M4 18h7M18 4v4M15 16v4",
    "policy": "M12 3l8 3v5c0 5-3.500 8.500-8 10-4.500-1.500-8-5-8-10V6zM8.500 12l2.500 2.500 4.500-5",
    "key": "M8 11a4 4 0 1 0 0 8 4 4 0 0 0 0-8zM11 12l9-9M16 7l3 3",
    "db": "M4 6c0-1.700 3.600-3 8-3s8 1.300 8 3-3.600 3-8 3-8-1.300-8-3zM4 6v12c0 1.700 3.600 3 8 3s8-1.300 8-3V6M4 12c0 1.700 3.600 3 8 3s8-1.300 8-3",
    "chip": "M7 7h10v10H7zM10 10h4v4h-4zM10 3v4M14 3v4M10 17v4M14 17v4M3 10h4M3 14h4M17 10h4M17 14h4",
    "box": "M12 3l8 4.500v9L12 21l-8-4.500v-9zM4 7.500l8 4.500 8-4.500M12 12v9",
    "server": "M4 4h16v7H4zM4 13h16v7H4zM8 7.500h.01M8 16.500h.01M12 7.500h5M12 16.500h5",
    "user": "M12 4a4 4 0 1 0 0 8 4 4 0 0 0 0-8zM4 21c.5-4 3.500-6 8-6s7.500 2 8 6",
    "mesh": "M12 3l7.500 4.500v9L12 21l-7.500-4.500v-9zM12 12l7.500-4.500M12 12v9M12 12L4.500 7.500",
    "filter": "M3 5h18l-7 8v6l-4 2v-8z",
    "lock": "M5 11h14v10H5zM8 11V8a4 4 0 0 1 8 0v3M12 15v2",
    "cluster": "M9 3h6v5H9zM3 16h6v5H3zM15 16h6v5h-6zM12 8v4M6 16v-4h12v4",
    "spark": "M12 3l2 7 7 2-7 2-2 7-2-7-7-2 7-2z",
    "relay": "M4 8h14l-4-4M20 16H6l4 4",
    "notebook": "M6 3h13v18H6zM3 7h5M3 12h5M3 17h5M11 8h5M11 12h5",
    "archive": "M3 4h18v5H3zM5 9v11h14V9M10 13h4",
    "globe": "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM3 12h18M12 3c3 3 3.500 6 3.500 9s-.5 6-3.500 9c-3-3-3.500-6-3.500-9s.5-6 3.500-9",
}


class Diagram:
    def __init__(self, name, height, label):
        self.name, self.h, self.label, self.under, self.over = name, height, label, [], []

    def text(self, x, y, s, size=13, color=INK, weight=400, anchor="start", halo=False):
        edge = ' stroke="#fff" stroke-width="5" stroke-linejoin="round" paint-order="stroke"' if halo else ""
        self.over.append(f'<text x="{x}" y="{y}" font-size="{size}" fill="{color}" font-weight="{weight}" text-anchor="{anchor}"{edge}>{html.escape(s)}</text>')

    def rect(self, x, y, w, h, fill="#fff", stroke=LINE, r=8, dash="", width=1.2, top=False):
        d = f' stroke-dasharray="{dash}"' if dash else ""
        (self.over if top else self.under).append(f'<rect x="{x}" y="{y}" width="{w}" height="{h}" rx="{r}" fill="{fill}" stroke="{stroke}" stroke-width="{width}"{d}/>')

    def icon(self, x, y, size, name, color):
        k = size * .58 / 24
        o = size * .21
        self.over.append(f'<rect x="{x}" y="{y}" width="{size}" height="{size}" rx="{round(size * .16, 1)}" fill="{color}"/>'
                         f'<path transform="translate({x + o:.1f} {y + o:.1f}) scale({k:.3f})" d="{ICONS[name]}" fill="none" stroke="#fff" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"/>')

    def zone(self, x, y, w, h, label, color, icon, fill="#fff", dash=""):
        """A labelled boundary, with its icon in the corner."""
        self.rect(x, y, w, h, fill, color, 4, dash, 1.6)
        self.icon(x, y, 30, icon, color)
        self.text(x + 40, y + 20, label, 14, color, 650)

    def node(self, cx, y, icon, title, sub="", color=BLUE):
        """An icon with its name below, 100 high."""
        self.icon(cx - 27, y, 54, icon, color)
        self.text(cx, y + 74, title, 14, INK, 650, "middle", True)
        for i, line in enumerate(sub.split("\n") if sub else []):
            self.text(cx, y + 91 + 16 * i, line, 12.5, MUTED, 400, "middle", True)

    def bar(self, x, y, w, h, icon, title, sub, color=BLUE):
        self.rect(x, y, w, h, "#fff", LINE)
        self.icon(x + 12, y + (h - 40) / 2, 40, icon, color)
        self.text(x + 64, y + h / 2 - 3, title, 14, INK, 650)
        self.text(x + 64, y + h / 2 + 15, sub, 12.5, MUTED)

    def line(self, pts, color=BLUE, both=False, dash="", width=1.8, end=True):
        """A path with square turns, and solid arrowheads."""
        def head(a, b):
            (x0, y0), (x, y) = a, b
            dx, dy = (x > x0) - (x < x0), (y > y0) - (y < y0)
            back = (x - 10 * dx, y - 10 * dy)
            self.over.append(f'<path d="M{x} {y}L{back[0] - 5 * dy} {back[1] - 5 * dx}L{back[0] + 5 * dy} {back[1] + 5 * dx}z" fill="{color}"/>')
            return x - 8 * dx, y - 8 * dy
        p = list(pts)
        if end:
            p[-1] = head(pts[-2], pts[-1])
        if both:
            p[0] = head(pts[1], pts[0])
        d = f' stroke-dasharray="{dash}"' if dash else ""
        self.under.append(f'<path d="M{"L".join(f"{x} {y}" for x, y in p)}" fill="none" stroke="{color}" stroke-width="{width}" stroke-linejoin="round"{d}/>')

    def step(self, x, y, n, color=NAVY):
        self.over.append(f'<circle cx="{x}" cy="{y}" r="11.5" fill="{color}" stroke="#fff" stroke-width="2"/>')
        self.text(x, y + 4.4, str(n), 12.5, "#fff", 700, "middle")

    def legend(self, y, steps, columns=2):
        rows = -(-len(steps) // columns)
        for i, s in enumerate(steps):
            x, yy = 34 + (i // rows) * (W - 40) / columns, y + (i % rows) * 30
            self.step(x, yy, i + 1)
            self.text(x + 20, yy + 4.5, s, 13.5, INK)

    def key(self, x, y, items):
        """Says what each kind of line means."""
        for label, color, dash in items:
            self.line([(x, y), (x + 34, y)], color, dash=dash, width=2.4)
            self.text(x + 44, y + 4.5, label, 12.5, MUTED)
            x += 62 + 6.8 * len(label)

    def save(self):
        label = html.escape(self.label, quote=True)
        (OUT / f"{self.name}.svg").write_text(
            f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {W} {self.h}" width="{W}" height="{self.h}" role="img" aria-label="{label}" font-family="{FONT}">'
            f'<title>{label}</title><rect width="{W}" height="{self.h}" fill="#fff"/>\n' + "\n".join(self.under + self.over) + "\n</svg>\n")


CONTROL, DATA = ("Control: what to run, status, billing", BLUE, ""), ("Job files", TEAL, "")


def overview():
    d = Diagram("arch-overview", 640, "Architecture: customers and provider machines both connect to the ComputeMesh control plane, and job files go directly between the customer's storage and the machine")
    d.zone(20, 20, 250, 480, "Customer company", SLATE, "user", "#fafbfc")
    d.zone(350, 20, 380, 350, "ComputeMesh control plane", BLUE, "mesh", "#f6f9ff")
    d.zone(810, 20, 290, 480, "Provider company", SLATE, "server", "#fafbfc")
    d.node(145, 76, "window", "Web console", "and command line")
    d.node(145, 208, "plug", "API and MCP", "CI/CD, AI assistants")
    d.node(145, 372, "bucket", "Object storage", "S3 compatible", TEAL)
    d.bar(376, 72, 328, 64, "api", "Web app and API", "HTTPS entry point")
    for cx, y, i, t, s in ((455, 160, "schedule", "Scheduler", "matches jobs"), (625, 160, "policy", "Policy and billing", "agreements, prices"),
                           (455, 264, "key", "Sign-in", "OpenID Connect"), (625, 264, "db", "Database", "PostgreSQL")):
        d.node(cx, y, i, t, s, BLUE if y < 200 else SLATE)
    d.line([(178, 103), (376, 103)])
    d.line([(178, 235), (310, 235), (310, 122), (376, 122)])
    d.rect(832, 72, 104, 406, "#fff", LINE)
    d.node(884, 200, "chip", "Agent", "connects\noutwards only", NAVY)
    d.zone(962, 150, 118, 250, "", NAVY, "lock", "#f5f7fa", "5 4")
    d.text(1000, 170, "Isolated", 13, NAVY, 650)
    d.node(1021, 212, "box", "Container", "one VM or\nsandbox per job", NAVY)
    d.line([(832, 103), (704, 103)])
    d.line([(936, 275), (962, 275)], NAVY)
    d.line([(178, 399), (832, 399)], TEAL, True, width=3)
    d.text(540, 426, "Job files go directly. They do not pass through ComputeMesh.", 13.500, TEAL, 650, "middle")
    d.step(294, 103, 1), d.step(770, 103, 2), d.step(949, 252, 3), d.step(294, 399, 4)
    d.key(350, 480, (CONTROL, DATA))
    d.legend(538, ["The customer describes the job: image, size and rules.", "The agent asks for work. Nothing connects into the provider.",
                   "The agent runs the job in a fresh, isolated environment.", "Input and result move with short-lived links."])
    d.text(34, 618, "Shown: signal-only mode, as on computemesh.io. A self-hosted server can also carry job files itself.", 12.5, MUTED)
    d.save()


def data():
    d = Diagram("arch-data", 474, "Where job data goes in signal-only mode and in default mode")
    for x, name, sub, color, direct in ((20, "Signal-only mode", "computemesh.io, or your own server", BLUE, True), (570, "Default mode", "your own server only", SLATE, False)):
        d.zone(x, 20, 530, 434, name, color, "mesh" if direct else "server", "#f8fbff" if direct else "#fafbfc")
        d.text(x + 510, 40, sub, 12.5, MUTED, 400, "end")
        a, m, b = x + 90, x + 265, x + 440
        d.node(m, 72, "mesh", "ComputeMesh", "")
        d.node(a, 218, "bucket", "You, your storage" if direct else "You", "" if direct else "upload and download", TEAL)
        d.node(b, 218, "chip", "Provider machine", "", NAVY)
        if direct:
            d.line([(a, 214), (a, 99), (m - 31, 99)])
            d.line([(b, 214), (b, 99), (m + 31, 99)])
            d.line([(a + 31, 245), (b - 31, 245)], TEAL, True, width=3)
            d.text(m, 272, "files, directly", 13, TEAL, 650, "middle")
            d.text(a + 8, 90, "job request", 12.5, BLUE)
            d.text(b - 8, 90, "status", 12.5, BLUE, 400, "end")
        else:
            d.line([(a, 214), (a, 99), (m - 31, 99)], TEAL, True, width=3)
            d.line([(b, 214), (b, 99), (m + 31, 99)], TEAL, True, width=3)
            d.text(a + 8, 90, "files and logs", 12.5, TEAL, 650)
            d.text(b - 8, 90, "files and logs", 12.5, TEAL, 650, "end")
        d.rect(x + 20, 326, 490, 110, "#fff")
        d.text(x + 36, 350, "What the ComputeMesh server holds", 13, INK, 650)
        for i, t in enumerate(("Job name, image, command, size, times and price", "Your storage key, encrypted", "Logs, only for jobs where you choose to keep them") if direct else
                              ("The same, plus input files, results and logs", "Each file up to 100 MB", "Larger files use your own storage, as on the left")):
            d.text(x + 36, 373 + 21 * i, t, 13, MUTED)
    d.save()


def job():
    d = Diagram("arch-job", 640, "The nine steps of a job between the customer, their storage, ComputeMesh and the provider machine")
    lanes = {"c": 120, "s": 390, "m": 680, "p": 980}
    for k, i, t, color in (("c", "user", "Customer", SLATE), ("s", "bucket", "Customer's storage", TEAL), ("m", "mesh", "ComputeMesh", BLUE), ("p", "chip", "Provider machine", NAVY)):
        x = lanes[k]
        d.rect(x - 100, 20, 200, 58, "#fff")
        d.icon(x - 90, 30, 38, i, color)
        d.text(x - 42, 54, t, 14, INK, 650)
        d.line([(x, 78), (x, 616)], LINE, dash="4 5", width=1.4, end=False)
    d.rect(973, 268, 14, 262, "#dbe6fb", BLUE, 3)
    steps = [("c", "s", "Put the input file in your storage", TEAL), ("c", "m", "Submit the job: image, size, rules", BLUE), ("p", "m", "Ask for work", BLUE),
             ("m", "p", "Job, lease and short-lived links", BLUE), ("p", "s", "Fetch the input", TEAL), None, ("p", "s", "Write the result", TEAL),
             ("p", "m", "Report time used", BLUE), ("m", "c", "Job finished, usage billed", BLUE)]
    for i, s in enumerate(steps):
        y = 118 + i * 56
        if s is None:
            d.rect(838, y - 23, 270, 46, "#f5f7fa", NAVY, 6, top=True)
            d.text(866, y - 3, "Run in a fresh VM or sandbox", 13.500, INK, 650)
            d.text(866, y + 14, "The lease is renewed while it runs", 12.5, MUTED)
            d.step(838, y, i + 1)
            continue
        a, b, label, color = s
        x0, x1 = lanes[a], lanes[b]
        sign = 1 if x1 > x0 else -1
        d.line([(x0 + (7 * sign if a == "p" and i > 2 else 0), y), (x1 - (7 if b == "p" else 0) * sign, y)], color, width=2.6 if color == TEAL else 1.8)
        d.step(x0 + 26 * sign, y, i + 1)
        lo, hi = min(x0, x1), max(x0, x1)
        mid = (lo + hi) / 2 if hi - lo < 350 else (lo + 140 if sign > 0 else hi - 145)
        d.text(mid + 8 * sign, y - 9, label, 13.500, INK, 500, "middle", True)
    d.save()


def network():
    d = Diagram("arch-network", 432, "What each kind of workload can reach on the network, and what can reach it")
    cols = (("box", "Jobs and notebooks", "VM or gVisor", ("Nothing", 1), ("None", 1), "Any machine you may use", BLUE),
            ("terminal", "Pods with SSH", "VM or gVisor", ("Nothing by default", 1), ("One port, your key only", 0), "Machines that offer SSH", BLUE),
            ("spark", "AI agents and CI builds", "Container", ("All the machine reaches", 0), ("None", 1), "Your own machines only", NAVY),
            ("cluster", "Rented clusters", "VM of its own", ("Internet only", 0), ("None", 1), "Providers who allow it", TEAL))
    w = 262
    for i, (icon, title, iso, out, into, where, color) in enumerate(cols):
        x = 20 + i * (w + 10.67)
        d.rect(x, 20, w, 350, "#fff", LINE, 8)
        d.rect(x, 20, w, 4, color, color, 2)
        d.icon(x + 18, 42, 44, icon, color)
        d.text(x + 74, 61, title, 14.5, INK, 650)
        d.text(x + 74, 80, iso, 12.5, MUTED)
        for j, (name, value) in enumerate((("Can reach", out), ("Incoming connections", into), ("Runs on", (where, None)))):
            y = 108 + j * 86
            d.line([(x + 18, y), (x + w - 18, y)], "#e2e8f0", width=1, end=False)
            d.text(x + 18, y + 25, name, 12.5, MUTED)
            closed = value[1]
            if closed is None:
                d.text(x + 18, y + 53, value[0], 14, INK, 650)
                continue
            d.icon(x + 18, y + 36, 22, "lock" if closed else "globe", BLUE if closed else SLATE)
            d.text(x + 48, y + 52, value[0], 14, INK, 650)
    d.text(W / 2, 404, "The machine's own agent only connects outwards. SSH is the one exception, and only where the owner offers it.", 13.5, INK, 500, "middle")
    d.save()


def placement():
    d = Diagram("arch-placement", 372, "Placement: a job's rules are compared with each machine's location, latency and protection")
    d.zone(20, 60, 236, 244, "Your job", SLATE, "user", "#fafbfc")
    for i, (a, b) in enumerate((("Location", "EU only"), ("Longest latency", "50 ms"), ("Protection", "Virtual machine"))):
        y = 108 + i * 62
        d.rect(38, y, 200, 50)
        d.text(52, y + 20, a, 12.5, MUTED)
        d.text(52, y + 38, b, 14, INK, 650)
    d.node(400, 145, "filter", "Placement", "every rule must match")
    d.line([(256, 172), (369, 172)])
    d.line([(431, 172), (540, 172)])
    d.zone(540, 20, 560, 324, "Partner machines", SLATE, "server", "#fafbfc")
    for i, (name, sub, ms, ok) in enumerate((("In your city", "Germany, virtual machine", "12 ms", True), ("In your region", "Netherlands, virtual machine", "38 ms", True), ("Far away", "Outside the EU", "140 ms", False))):
        y = 66 + i * 90
        color = TEAL if ok else SLATE
        d.rect(560, y, 520, 74, "#fff" if ok else "#f1f5f9", LINE)
        d.icon(576, y + 16, 42, "server", color)
        d.text(634, y + 34, name, 14.5, INK, 650)
        d.text(634, y + 53, sub, 12.5, MUTED)
        d.text(892, y + 43, ms, 17, color, 700, "end")
        d.rect(920, y + 23, 142, 28, "#e6f4f1" if ok else "#fdecea", "none", 14)
        d.text(991, y + 42, "Can run the job" if ok else "Filtered out", 13, color if ok else RED, 650, "middle")
    d.text(20, 340, "The figures are examples.", 12.5, MUTED)
    d.save()


def ssh():
    d = Diagram("arch-ssh", 474, "SSH: the customer connects straight to a pod on the provider's machine; ComputeMesh only passes on the address and the machine's host key")
    d.zone(20, 180, 250, 190, "Customer", SLATE, "user", "#fafbfc")
    d.node(145, 236, "terminal", "ssh", "your private key stays here")
    d.zone(400, 20, 260, 116, "ComputeMesh", BLUE, "mesh", "#f6f9ff")
    d.text(530, 78, "Passes on the address", 14, INK, 650, "middle")
    d.text(530, 99, "and the machine's host key", 14, INK, 650, "middle")
    d.zone(400, 180, 700, 190, "Provider company", SLATE, "server", "#fafbfc")
    d.node(530, 236, "policy", "Firewall", "one open port", SLATE)
    d.node(740, 236, "chip", "Agent", "accepts only the job's key", NAVY)
    d.zone(890, 200, 190, 152, "Isolated", NAVY, "lock", "#f5f7fa", "5 4")
    d.node(985, 242, "box", "Your pod", "never the machine itself", NAVY)
    d.line([(178, 263), (499, 263)], TEAL, width=3)
    d.line([(561, 263), (709, 263)], TEAL, width=3)
    d.line([(771, 263), (954, 263)], TEAL, width=3)
    d.line([(740, 232), (740, 78), (660, 78)])
    d.line([(400, 78), (145, 78), (145, 180)])
    d.step(740, 150, 1), d.step(272, 78, 2), d.step(335, 263, 3), d.step(835, 263, 4)
    d.legend(410, ["The agent reports the machine's host key.", "You see the address and host key on the job's page.",
                   "You connect directly. ComputeMesh carries no traffic.", "The agent opens a shell inside the pod only."])
    d.save()


def session():
    d = Diagram("arch-session", 396, "A notebook session is relayed by the server over a connection that the machine opened")
    d.zone(20, 20, 220, 260, "Customer", SLATE, "user", "#fafbfc")
    d.node(130, 98, "window", "Browser", "JupyterLab")
    d.zone(350, 20, 380, 260, "Your ComputeMesh server", BLUE, "mesh", "#f6f9ff")
    d.node(445, 98, "policy", "Session check", "owner, job running")
    d.node(635, 98, "relay", "Relay", "HTTP and WebSocket")
    d.zone(820, 20, 280, 260, "Provider company", SLATE, "server", "#fafbfc")
    d.node(890, 98, "chip", "Agent", "connects\noutwards only", NAVY)
    d.zone(958, 66, 124, 178, "Isolated", NAVY, "lock", "#f5f7fa", "5 4")
    d.node(1020, 114, "notebook", "Notebook", "no network", NAVY)
    d.line([(161, 125), (414, 125)], both=True)
    d.line([(476, 125), (604, 125)], both=True)
    d.line([(859, 125), (666, 125)])
    d.line([(921, 141), (989, 141)], NAVY)
    d.step(295, 125, 1), d.step(775, 125, 2), d.step(946, 141, 3)
    d.legend(316, ["The notebook has its own web address and a private session.", "The agent opens a connection for each browser connection.",
                   "The agent joins it to the notebook inside the isolated environment."], 1)
    d.save()


def hosting():
    d = Diagram("arch-hosting", 520, "Hosting on one server: a proxy in front of the server and sign-in, separate databases, and encrypted backups")
    d.node(100, 120, "user", "People", "browser, CLI", SLATE)
    d.node(100, 262, "chip", "Machines", "agents", NAVY)
    d.zone(230, 20, 590, 400, "Your server", BLUE, "server", "#f6f9ff")
    d.node(320, 192, "policy", "Proxy", "HTTPS certificates")
    d.node(520, 82, "api", "ComputeMesh", "app, API, scheduler")
    d.node(520, 290, "key", "Keycloak", "sign-in")
    d.node(720, 82, "db", "Database", "computemesh", SLATE)
    d.node(720, 290, "db", "Database", "keycloak", SLATE)
    d.zone(900, 20, 200, 230, "Off the server", TEAL, "archive", "#f3faf9")
    d.node(1000, 88, "bucket", "Object storage", "encrypted backups", TEAL)
    d.zone(900, 280, 200, 140, "Offline, with you", SLATE, "lock", "#fafbfc")
    d.node(1000, 318, "key", "Backup key", "opens the backups", SLATE)
    d.line([(131, 147), (190, 147), (190, 210), (289, 210)])
    d.line([(131, 289), (190, 289), (190, 228), (289, 228)])
    d.line([(351, 210), (420, 210), (420, 109), (489, 109)])
    d.line([(351, 228), (420, 228), (420, 317), (489, 317)])
    d.line([(551, 109), (689, 109)], SLATE)
    d.line([(551, 317), (689, 317)], SLATE)
    d.line([(820, 196), (860, 196), (860, 115), (969, 115)], TEAL, width=2.6)
    d.step(190, 178, 1), d.step(190, 258, 1), d.step(620, 109, 2), d.step(620, 317, 2), d.step(860, 160, 3)
    d.legend(458, ["Only ports 80 and 443 are open.", "Each service has its own login and cannot open the other's database.",
                   "Every night, a backup is encrypted before it leaves the server."])
    d.save()


for draw in (overview, data, job, network, placement, ssh, session, hosting):
    draw()
