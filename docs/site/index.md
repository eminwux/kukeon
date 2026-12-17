---
template: home.html
title: "Kukeon: self-hosted Linux terminals and AI coding agents"
description: Self-host persistent Linux terminals and AI coding agents with Kukeon. Manage containerized workspaces in a browser or from the CLI and reconnect after disconnecting.
hide:
  - navigation
  - toc
---

<section class="kk-hero" markdown>

# Kukeon — The workbench for terminal lovers. Built for humans and agents.

<div class="kk-billboard" data-face="yellow" role="region" aria-roledescription="carousel" aria-label="Kukeon billboards">
<div class="kk-billboard__lamps" aria-hidden="true"><span></span><span></span><span></span></div>
<div class="kk-billboard__face">
<div class="kk-billboard__brand">
<p class="kk-billboard__lockup"><svg class="kk-billboard__mark" viewBox="0 0 24 24" width="34" height="34" aria-hidden="true"><rect width="24" height="24" rx="5.5"></rect><g transform="translate(2.4 2.4) scale(.8)" fill="none" stroke-width="2.4" stroke-linecap="round"><path d="M3 4.5h18M5 8.5h14M7.5 12.5h9.5M9 16.5h6M10.5 20.5h3"></path></g></svg><span>kukeon</span></p>
<p class="kk-billboard__tagline">Unleash the terminal.</p>
</div>
<ol class="kk-billboard__ads">
<li class="kk-ad kk-ad--headline" data-face="yellow"><p class="kk-ad__claim"><span>Kukeon —</span> <span>The workbench for terminal lovers.</span></p><p class="kk-ad__support">Built for humans and agents.</p></li>
<li class="kk-ad" data-face="violet"><p class="kk-ad__claim">Smart terminals.</p><p class="kk-ad__support">Each with its own image, shell and tools.</p></li>
<li class="kk-ad" data-face="vermilion"><p class="kk-ad__claim">Agents are first-class.</p><p class="kk-ad__support">Claude Code, Codex and OpenCode, each in a cell of its own.</p></li>
<li class="kk-ad" data-face="teal"><p class="kk-ad__claim">Terminal as Code.</p><p class="kk-ad__support">Environments in YAML, applied with kuke apply -f.</p></li>
<li class="kk-ad" data-face="sky"><p class="kk-ad__claim">Close the browser.</p><p class="kk-ad__support">It keeps running.</p></li>
<li class="kk-ad" data-face="pink"><p class="kk-ad__claim">Share a terminal.</p><p class="kk-ad__support">People and agents attach to the same cell at once.</p></li>
<li class="kk-ad" data-face="white"><p class="kk-ad__claim">Put it on a schedule.</p><p class="kk-ad__support">Start a fresh cell on schedule. Skip overlapping runs.</p></li>
<li class="kk-ad" data-face="lavender"><p class="kk-ad__claim">Linux-native.</p><p class="kk-ad__support">containerd and cgroups. No Docker or Kubernetes required.</p></li>
</ol>
<div class="kk-billboard__install">
<div class="kk-billboard__screen">
<code class="kk-install__cmd"><span>curl</span> <span>-fsSL</span> <span>https://kukeon.io/install.sh</span> <span>|</span> <span>bash</span></code>
<div class="kk-billboard__term" aria-hidden="true"></div>
</div>
<button class="kk-install__copy" type="button" data-clipboard-text="curl -fsSL https://kukeon.io/install.sh | bash" aria-label="Copy install command" title="Copy install command"></button>
</div>
</div>
<p class="kk-billboard__plate"><a href="https://eminwux.com" rel="author">built by <span>@eminwux</span></a></p>
<div class="kk-billboard__catwalk" aria-hidden="true"></div>
<div class="kk-billboard__posts" aria-hidden="true"></div>
<div class="kk-billboard__controls" hidden>
<button class="kk-billboard__ctl" type="button" data-kk-do="prev" aria-label="Previous billboard"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M15 18l-6-6 6-6"></path></svg></button>
<button class="kk-billboard__ctl" type="button" data-kk-do="toggle" aria-label="Pause billboards"><svg class="kk-billboard__pause" viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" aria-hidden="true"><path d="M8 5v14M16 5v14"></path></svg><svg class="kk-billboard__play" viewBox="0 0 24 24" width="16" height="16" fill="currentColor" aria-hidden="true"><path d="M7 4.5v15l12.5-7.5z"></path></svg></button>
<span class="kk-billboard__dots"></span>
<button class="kk-billboard__ctl" type="button" data-kk-do="next" aria-label="Next billboard"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M9 18l6-6-6-6"></path></svg></button>
</div>
</div>

<p class="kk-lead">Kukeon is an open-source, terminal-native and agent-native Linux workbench you host on your own server.</p>

<div class="kk-actions" markdown>

[Read the docs](getting-started.md){ .kk-btn .kk-btn--primary }
<a class="kk-btn kk-btn--secondary" data-kk-github-star href="https://github.com/eminwux/kukeon" target="_blank" rel="noopener" aria-label="Star on GitHub (opens in a new tab)"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round" aria-hidden="true"><path d="M12 2l3.1 6.3 6.9 1-5 4.9 1.2 6.9-6.2-3.3-6.2 3.3L7 14.2 2 9.3l6.9-1z"></path></svg>Star on GitHub</a>

</div>

<p class="kk-platform">Linux amd64 and arm64 · cgroup v2 · containerd</p>

<figure class="kk-shot kk-shot--hero" markdown>

[![The Kukeon web UI on the Workbench, shown with demo data. A sidebar lists six cells: three agents and three Shells. Above the grid, a strip reads Memory 3.4 GiB of 32 GiB and CPU 1.2 of 8. Six tiles each show the last lines of a cell's terminal with its CPU and memory, and the side panel holds the debian-1 Shell's terminal.](assets/screenshots/console.png){ width="1600" height="1000" loading="lazy" }](assets/screenshots/console.png){ .kk-only-wide }
![The Workbench in a phone-width browser, shown with demo data: a menu button, the Workbench and Manage switch and New in the top bar, the memory and CPU strip, and the tiles of a Claude agent and a Codex agent, one above the other.](assets/screenshots/console-narrow.png){ .kk-only-narrow width="390" height="844" loading="lazy" }

<figcaption markdown>The Workbench: each cell is a tile with the last lines of its terminal and its CPU and memory use. Shown with demo data.</figcaption>

</figure>

</section>

<section class="kk-section kk-what" markdown>

<p class="kk-label">Overview</p>

## Run persistent Linux terminals and AI agents on your own infrastructure { #what-is-kukeon }

<p class="kk-section__lead">Give each project a shell with its own tools, or run Claude Code and Codex side by side. Each workspace, called a cell, runs one or more containers on your Linux host. Close the browser and the work keeps running. Reconnect to a live terminal from the browser or with <code>kuke attach</code>.</p>

<p class="kk-section__lead">A trusted agent can also use the CLI to create cells, run commands and leave a terminal open for a human to inspect or take over. The web UI has one shared admin login.</p>

<ul class="kk-facts" markdown>
<li markdown>**[Run multiple terminals side by side in the browser](use-cases/multiple-terminals.md)** The Workbench tiles every terminal, each from its own image.</li>
<li markdown>**[Run several AI coding agents in parallel](use-cases/parallel-ai-agents.md)** Claude Code and Codex, in separate cells with separate checkouts.</li>
<li markdown>**[Keep terminals running after you close the browser or SSH](use-cases/persistent-terminals.md)** Reattach from the web UI or with `kuke attach`.</li>
<li markdown>**[Let an agent manage terminals and share control](use-cases/share-a-terminal.md)** Provision a shell, inspect its screen and attach together.</li>
<li markdown>**[One isolated terminal per project](use-cases/isolated-terminal-per-project.md)** Its own image, tools and checkout, defined as code.</li>
<li markdown>**[Kukeon vs tmux, screen, Zellij, dev containers and Docker](use-cases/kukeon-vs-tmux-screen-zellij-dev-containers.md)** What each does, and when to use which.</li>
</ul>

</section>

<section class="kk-section" markdown>

<p class="kk-label">Concepts</p>

## How Kukeon works

<div class="kk-whiteboard" data-face="yellow" role="region" aria-roledescription="carousel" aria-label="How Kukeon works, on a whiteboard">
<div class="kk-whiteboard__board">
<ol class="kk-whiteboard__slides">
<li class="kk-slide" data-face="yellow">
<svg class="kk-whiteboard__sketch" viewBox="0 0 400 260" role="img" aria-label="A Blueprint with a Config on top of it. An arrow leads from the Config to a cell. Inside the cell, a root container running kukepause sits above two containers that join it; one is an attachable container, marked with a terminal prompt."><g class="kk-whiteboard__ink"><path d="M14 44 L116 42 L118 140 L12 142 Z"></path><text x="24" y="64">Blueprint</text></g><g class="kk-whiteboard__note" data-face="yellow"><path d="M36 82 L140 80 L142 170 L34 172 Z"></path><text class="kk-whiteboard__big" x="50" y="132">Config</text></g><g class="kk-whiteboard__ink kk-whiteboard__ink--red"><path d="M146 126 Q164 112 182 124"></path><path d="M172 116 L183 125 L170 130"></path></g><g class="kk-whiteboard__ink kk-whiteboard__ink--blue"><path class="kk-whiteboard__dash" d="M190 22 L390 24 L388 240 L192 238 Z"></path><text x="202" y="44">cell</text></g><g class="kk-whiteboard__ink"><path d="M204 56 L376 54 L374 102 L206 104 Z"></path><text x="216" y="76">root container</text><text class="kk-whiteboard__mono" x="216" y="94">kukepause</text><path d="M206 130 L282 128 L284 226 L204 224 Z"></path><path d="M294 128 L374 130 L372 224 L296 226 Z"></path><text class="kk-whiteboard__small" x="306" y="214">container</text></g><g class="kk-whiteboard__ink kk-whiteboard__ink--green"><text class="kk-whiteboard__prompt" x="220" y="182">&gt;_</text><text class="kk-whiteboard__small" x="212" y="214">attachable</text></g><g class="kk-whiteboard__ink kk-whiteboard__ink--violet"><path d="M244 128 L244 108"></path><path d="M238 114 L244 106 L250 114"></path><path d="M334 128 L334 108"></path><path d="M328 114 L334 106 L340 114"></path></g></svg>
<div class="kk-slide__text">
<h3 class="kk-slide__claim">Cells from Configs.</h3>
<p class="kk-slide__support">A Config fills a Blueprint, and you run cells from it. In each cell your containers join one root container, kukepause by default. The attachable one is a terminal you open in the browser or with <code>kuke attach</code>.</p>
<p class="kk-slide__more"><a class="kk-more" href="concepts/cell/">Learn more about cells</a></p>
</div>
</li>
<li class="kk-slide" data-face="violet">
<svg class="kk-whiteboard__sketch" viewBox="0 0 400 260" role="img" aria-label="One Config with four arrows fanning out to four cells, named cc-3f9a1c, cc-8d02e7, cc-a41b55 and cc-07c2d4. Under the Config, the label kukeon.io/config=cc that every one of them carries."><g class="kk-whiteboard__note" data-face="violet"><path d="M18 88 L126 86 L128 170 L16 172 Z"></path><text class="kk-whiteboard__big" x="32" y="122">Config</text><text class="kk-whiteboard__mono" x="32" y="150">cc</text></g><g class="kk-whiteboard__ink kk-whiteboard__ink--red"><path d="M132 112 Q190 40 244 42"></path><path d="M234 34 L245 42 L234 50"></path><path d="M134 124 Q190 100 244 104"></path><path d="M234 96 L245 104 L234 112"></path><path d="M134 136 Q190 160 244 160"></path><path d="M234 152 L245 160 L234 168"></path><path d="M132 150 Q190 220 244 220"></path><path d="M234 212 L245 220 L234 228"></path></g><g class="kk-whiteboard__ink kk-whiteboard__ink--blue"><path d="M252 20 L388 22 L386 64 L254 62 Z"></path><text class="kk-whiteboard__mono" x="268" y="48">cc-3f9a1c</text><path d="M252 82 L386 84 L388 126 L254 124 Z"></path><text class="kk-whiteboard__mono" x="268" y="110">cc-8d02e7</text><path d="M254 138 L388 140 L386 182 L252 180 Z"></path><text class="kk-whiteboard__mono" x="268" y="166">cc-a41b55</text><path d="M252 198 L386 196 L388 240 L254 242 Z"></path><text class="kk-whiteboard__mono" x="268" y="224">cc-07c2d4</text></g><g class="kk-whiteboard__ink kk-whiteboard__ink--green"><text class="kk-whiteboard__mono kk-whiteboard__small" x="16" y="208">kukeon.io/</text><text class="kk-whiteboard__mono kk-whiteboard__small" x="16" y="226">config=cc</text></g></svg>
<div class="kk-slide__text">
<h3 class="kk-slide__claim">One Config, many cells.</h3>
<p class="kk-slide__support">Each run of a Config starts a new cell with a fresh name. They all carry the Config's label, so <code>kuke get cells -l kukeon.io/config=cc</code> lists them together.</p>
<p class="kk-slide__more"><a class="kk-more" href="manifests/config/#lineage-not-identity">Learn more about Configs</a></p>
</div>
</li>
<li class="kk-slide" data-face="vermilion">
<svg class="kk-whiteboard__sketch" viewBox="0 0 400 260" role="img" aria-label="A Config that names the claude-code Blueprint, a repo, my-project, and a secret, api-token. An arrow leads to a cell holding a Claude Code container, marked with a terminal prompt, and a checkout of my-project."><g class="kk-whiteboard__note" data-face="vermilion"><path d="M14 26 L170 24 L172 224 L12 226 Z"></path><text class="kk-whiteboard__big" x="28" y="62">Config</text><text class="kk-whiteboard__mono kk-whiteboard__small" x="28" y="96">blueprint:</text><text class="kk-whiteboard__mono kk-whiteboard__small" x="40" y="114">claude-code</text><text class="kk-whiteboard__mono kk-whiteboard__small" x="28" y="144">repo:</text><text class="kk-whiteboard__mono kk-whiteboard__small" x="40" y="162">my-project</text><text class="kk-whiteboard__mono kk-whiteboard__small" x="28" y="192">secret:</text><text class="kk-whiteboard__mono kk-whiteboard__small" x="40" y="210">api-token</text></g><g class="kk-whiteboard__ink kk-whiteboard__ink--red"><path d="M178 122 Q190 108 206 120"></path><path d="M196 112 L207 121 L194 126"></path></g><g class="kk-whiteboard__ink kk-whiteboard__ink--blue"><path class="kk-whiteboard__dash" d="M212 24 L390 22 L388 238 L214 240 Z"></path><text x="224" y="46">cell</text></g><g class="kk-whiteboard__ink"><path d="M226 60 L376 58 L374 128 L228 130 Z"></path><text x="240" y="84">Claude Code</text><path d="M232 158 L270 158 L278 168 L374 166 L372 224 L230 226 Z"></path><text class="kk-whiteboard__mono kk-whiteboard__small" x="244" y="200">my-project</text></g><g class="kk-whiteboard__ink kk-whiteboard__ink--green"><text class="kk-whiteboard__prompt" x="240" y="118">&gt;_</text></g><g class="kk-whiteboard__ink kk-whiteboard__ink--violet"><circle cx="350" cy="190" r="4"></circle><circle cx="350" cy="214" r="4"></circle><circle cx="362" cy="196" r="4"></circle><path d="M350 194 L350 210"></path><path d="M362 200 Q362 210 352 212"></path></g></svg>
<div class="kk-slide__text">
<h3 class="kk-slide__claim">Your agent, as a Config.</h3>
<p class="kk-slide__support">A Config can set up Claude Code for your project. The Blueprint brings the agent's image and harness; the Config fills in your repo, your model and the secrets it needs.</p>
<p class="kk-slide__more"><a class="kk-more" href="guides/run-claude-code/">Learn more about running Claude Code</a></p>
</div>
</li>
<li class="kk-slide" data-face="teal">
<svg class="kk-whiteboard__sketch" viewBox="0 0 400 260" role="img" aria-label="Three sticky notes, tf-prd, tf-dev and tf-test, each with its own key for its own secrets. An arrow leads from each note to a cell of its own."><g class="kk-whiteboard__note" data-face="yellow"><path d="M16 24 L124 20 L126 98 L18 102 Z"></path><text class="kk-whiteboard__mono kk-whiteboard__bold" x="30" y="54">tf-prd</text></g><g class="kk-whiteboard__note" data-face="sky"><path d="M146 22 L254 24 L252 100 L144 98 Z"></path><text class="kk-whiteboard__mono kk-whiteboard__bold" x="160" y="54">tf-dev</text></g><g class="kk-whiteboard__note" data-face="pink"><path d="M278 20 L386 24 L384 102 L276 98 Z"></path><text class="kk-whiteboard__mono kk-whiteboard__bold" x="290" y="54">tf-test</text></g><g class="kk-whiteboard__ink"><circle cx="40" cy="78" r="7"></circle><path d="M47 78 L74 78 M66 78 L66 86 M72 78 L72 84"></path><circle cx="170" cy="78" r="7"></circle><path d="M177 78 L204 78 M196 78 L196 86 M202 78 L202 84"></path><circle cx="300" cy="78" r="7"></circle><path d="M307 78 L334 78 M326 78 L326 86 M332 78 L332 84"></path></g><g class="kk-whiteboard__ink kk-whiteboard__ink--red"><path d="M70 110 Q66 132 70 154"></path><path d="M62 146 L70 156 L77 146"></path><path d="M200 110 Q204 132 200 154"></path><path d="M192 146 L200 156 L207 146"></path><path d="M330 110 Q326 132 330 154"></path><path d="M322 146 L330 156 L337 146"></path></g><g class="kk-whiteboard__ink kk-whiteboard__ink--blue"><path class="kk-whiteboard__dash" d="M16 164 L124 162 L126 238 L14 240 Z"></path><path class="kk-whiteboard__dash" d="M146 162 L254 164 L256 240 L144 238 Z"></path><path class="kk-whiteboard__dash" d="M276 164 L386 162 L384 238 L278 240 Z"></path><text x="30" y="186">cell</text><text x="160" y="186">cell</text><text x="290" y="186">cell</text></g><g class="kk-whiteboard__ink kk-whiteboard__ink--green"><text class="kk-whiteboard__prompt" x="30" y="224">&gt;_</text><text class="kk-whiteboard__prompt" x="160" y="224">&gt;_</text><text class="kk-whiteboard__prompt" x="290" y="224">&gt;_</text></g></svg>
<div class="kk-slide__text">
<h3 class="kk-slide__claim">One Config per environment.</h3>
<p class="kk-slide__support">Write a Config for each environment you work in, such as the Terraform environments <code>tf-prd</code>, <code>tf-dev</code> and <code>tf-test</code>. Each one fills in its own secrets and environment variables, so production credentials reach only production cells.</p>
<p class="kk-slide__more"><a class="kk-more" href="manifests/config/">Learn more about Configs</a></p>
</div>
</li>
<li class="kk-slide" data-face="pink">
<svg class="kk-whiteboard__sketch" viewBox="0 0 400 260" role="img" aria-label="A repo of your own holds three roles: pm with the skills groom and doc, dev with issue and changes, and rev with review-pr. kuke team leads each role to a cell of its own."><g class="kk-whiteboard__ink"><path d="M128 10 L272 12 L270 50 L130 48 Z"></path><text x="146" y="36">your roles repo</text><path d="M160 50 L72 82 M200 50 L200 82 M240 50 L328 82"></path></g><g class="kk-whiteboard__note" data-face="pink"><path d="M12 84 L128 82 L130 162 L10 164 Z"></path><text class="kk-whiteboard__big" x="30" y="112">pm</text></g><g class="kk-whiteboard__note" data-face="pink"><path d="M142 82 L260 84 L258 164 L140 162 Z"></path><text class="kk-whiteboard__big" x="160" y="112">dev</text></g><g class="kk-whiteboard__note" data-face="pink"><path d="M272 84 L390 82 L392 162 L270 164 Z"></path><text class="kk-whiteboard__big" x="290" y="112">rev</text></g><g class="kk-whiteboard__ink kk-whiteboard__ink--violet"><rect x="22" y="124" width="50" height="22" rx="11"></rect><text class="kk-whiteboard__mono kk-whiteboard__tiny" x="31" y="139">groom</text><rect x="76" y="124" width="38" height="22" rx="11"></rect><text class="kk-whiteboard__mono kk-whiteboard__tiny" x="85" y="139">doc</text><rect x="146" y="124" width="46" height="22" rx="11"></rect><text class="kk-whiteboard__mono kk-whiteboard__tiny" x="153" y="139">issue</text><rect x="196" y="124" width="60" height="22" rx="11"></rect><text class="kk-whiteboard__mono kk-whiteboard__tiny" x="203" y="139">changes</text><rect x="280" y="124" width="76" height="22" rx="11"></rect><text class="kk-whiteboard__mono kk-whiteboard__tiny" x="288" y="139">review-pr</text></g><g class="kk-whiteboard__ink kk-whiteboard__ink--red"><path d="M70 170 L70 192"></path><path d="M63 186 L70 194 L77 186"></path><path d="M200 170 L200 192"></path><path d="M193 186 L200 194 L207 186"></path><path d="M330 170 L330 192"></path><path d="M323 186 L330 194 L337 186"></path></g><g class="kk-whiteboard__ink kk-whiteboard__ink--blue"><path class="kk-whiteboard__dash" d="M16 200 L126 202 L124 246 L18 244 Z"></path><path class="kk-whiteboard__dash" d="M146 202 L256 200 L254 246 L144 244 Z"></path><path class="kk-whiteboard__dash" d="M276 200 L386 202 L384 244 L278 246 Z"></path><text x="30" y="229">cell</text><text x="160" y="229">cell</text><text x="290" y="229">cell</text></g><g class="kk-whiteboard__ink kk-whiteboard__ink--green"><text class="kk-whiteboard__mono kk-whiteboard__small" x="84" y="186">kuke team</text></g></svg>
<div class="kk-slide__text">
<h3 class="kk-slide__claim">Bring your own team.</h3>
<p class="kk-slide__support">Define roles and their skills in a Git repo of your own. <code>kuke team</code> renders a Config for each role and harness, and each agent runs in a cell of its own.</p>
<p class="kk-slide__more"><a class="kk-more" href="concepts/team/">Learn more about teams</a></p>
</div>
</li>
<li class="kk-slide" data-face="sky">
<svg class="kk-whiteboard__sketch" viewBox="0 0 400 260" role="img" aria-label="A Dockerfile, FROM debian, RUN apt-get install, COPY, feeds kuke build, which runs kukebuild. It produces the image my-tools:dev, which lands in the realm's containerd namespace."><g class="kk-whiteboard__ink"><path d="M14 30 L150 28 L152 206 L12 208 Z"></path><text x="28" y="56">Dockerfile</text></g><g class="kk-whiteboard__ink kk-whiteboard__ink--blue"><text class="kk-whiteboard__mono kk-whiteboard__small" x="28" y="96">FROM debian</text><text class="kk-whiteboard__mono kk-whiteboard__small" x="28" y="124">RUN apt-get</text><text class="kk-whiteboard__mono kk-whiteboard__small" x="44" y="142">install …</text><text class="kk-whiteboard__mono kk-whiteboard__small" x="28" y="170">COPY . /src</text></g><g class="kk-whiteboard__ink kk-whiteboard__ink--red"><path d="M156 118 Q166 106 176 118"></path><path d="M167 112 L178 119 L166 124"></path><path d="M302 118 Q309 106 316 118"></path><path d="M307 112 L318 119 L306 124"></path><path d="M357 156 L357 178"></path><path d="M350 172 L357 180 L364 172"></path></g><g class="kk-whiteboard__ink kk-whiteboard__ink--green"><path d="M182 88 L298 86 L300 152 L180 154 Z"></path><text class="kk-whiteboard__mono kk-whiteboard__bold" x="192" y="114">kuke build</text><text class="kk-whiteboard__mono kk-whiteboard__small" x="192" y="138">kukebuild</text></g><g class="kk-whiteboard__note" data-face="sky"><path d="M322 92 L392 90 L394 150 L320 152 Z"></path><text class="kk-whiteboard__mono kk-whiteboard__tiny" x="330" y="118">my-tools</text><text class="kk-whiteboard__mono kk-whiteboard__tiny" x="330" y="136">:dev</text></g><g class="kk-whiteboard__ink"><ellipse cx="352" cy="194" rx="44" ry="9"></ellipse><path d="M308 194 L308 234 Q352 250 396 234 L396 194"></path><text class="kk-whiteboard__small" x="318" y="226">containerd</text></g></svg>
<div class="kk-slide__text">
<h3 class="kk-slide__claim">Build your images.</h3>
<p class="kk-slide__support"><code>kuke build</code> builds a Dockerfile with kukebuild, kukeon's builder, and writes the image into the realm's containerd namespace. You don't need Docker or a separate BuildKit daemon.</p>
<p class="kk-slide__more"><a class="kk-more" href="cli/kuke-build/">Learn more about kuke build</a></p>
</div>
</li>
<li class="kk-slide" data-face="white">
<svg class="kk-whiteboard__sketch" viewBox="0 0 400 260" role="img" aria-label="A cell drawn as the boundary of its shared namespaces, net, ipc and uts, holding the root container and one other container. Beside it, the cell's cgroup v2 directory with two gauges, cpu.weight and memory.max."><g class="kk-whiteboard__ink kk-whiteboard__ink--blue"><path class="kk-whiteboard__dash" d="M14 20 L248 22 L246 238 L16 236 Z"></path><text x="28" y="46">cell</text><text class="kk-whiteboard__mono kk-whiteboard__small" x="28" y="70">namespaces:</text><text class="kk-whiteboard__mono kk-whiteboard__small" x="28" y="88">net, ipc, uts</text></g><g class="kk-whiteboard__ink"><path d="M30 112 L124 110 L126 218 L28 220 Z"></path><text class="kk-whiteboard__small" x="42" y="140">root</text><path d="M138 110 L232 112 L230 220 L136 218 Z"></path><text class="kk-whiteboard__small" x="150" y="140">container</text></g><g class="kk-whiteboard__ink kk-whiteboard__ink--green"><path d="M264 20 L390 22 L388 238 L266 236 Z"></path><text x="278" y="46">cgroup v2</text><text class="kk-whiteboard__mono kk-whiteboard__tiny" x="278" y="92">cpu.weight</text><path d="M278 100 L376 100 L376 120 L278 120 Z"></path><text class="kk-whiteboard__mono kk-whiteboard__tiny" x="278" y="166">memory.max</text><path d="M278 174 L376 174 L376 194 L278 194 Z"></path></g><g class="kk-whiteboard__ink kk-whiteboard__ink--violet"><rect class="kk-whiteboard__fill" x="281" y="103" width="52" height="14"></rect><rect class="kk-whiteboard__fill" x="281" y="177" width="72" height="14"></rect></g></svg>
<div class="kk-slide__text">
<h3 class="kk-slide__claim">Plain Linux primitives.</h3>
<p class="kk-slide__support">Isolation comes from the kernel. A cell's containers share its network, IPC and UTS namespaces, and every cell has its own cgroup v2 directory under <code>/sys/fs/cgroup/kukeon</code>.</p>
<p class="kk-slide__more"><a class="kk-more" href="concepts/cgroups/">Learn more about cgroups</a></p>
</div>
</li>
<li class="kk-slide" data-face="lavender">
<svg class="kk-whiteboard__sketch" viewBox="0 0 400 260" role="img" aria-label="The kuke CLI and the web UI both send their requests to kukeond, which drives containerd, which runs the cells. To the side, Docker and Kubernetes are crossed out."><g class="kk-whiteboard__ink"><path d="M20 12 L132 14 L130 52 L22 50 Z"></path><text class="kk-whiteboard__mono kk-whiteboard__bold" x="52" y="38">kuke</text><path d="M160 14 L272 12 L270 52 L162 50 Z"></path><text x="186" y="38">web UI</text><path d="M96 162 L240 160 L242 198 L94 200 Z"></path><text x="116" y="186">containerd</text></g><g class="kk-whiteboard__note" data-face="lavender"><path d="M96 86 L242 84 L240 126 L94 128 Z"></path><text class="kk-whiteboard__mono kk-whiteboard__bold" x="128" y="112">kukeond</text></g><g class="kk-whiteboard__ink kk-whiteboard__ink--red"><path d="M80 54 Q96 66 124 80"></path><path d="M112 80 L125 81 L118 70"></path><path d="M214 54 Q202 66 192 80"></path><path d="M189 68 L191 81 L202 74"></path><path d="M168 130 L168 154"></path><path d="M161 148 L168 156 L175 148"></path><path d="M126 202 L80 222 M168 202 L168 222 M210 202 L256 222"></path></g><g class="kk-whiteboard__ink kk-whiteboard__ink--blue"><path class="kk-whiteboard__dash" d="M30 224 L118 222 L120 252 L28 250 Z"></path><path class="kk-whiteboard__dash" d="M126 224 L212 222 L214 252 L124 250 Z"></path><path class="kk-whiteboard__dash" d="M220 222 L308 224 L306 252 L222 250 Z"></path><text class="kk-whiteboard__small" x="58" y="243">cell</text><text class="kk-whiteboard__small" x="154" y="243">cell</text><text class="kk-whiteboard__small" x="250" y="243">cell</text></g><g class="kk-whiteboard__ink kk-whiteboard__ink--violet"><text class="kk-whiteboard__small" x="292" y="112">Docker</text><text class="kk-whiteboard__small" x="292" y="150">Kubernetes</text></g><g class="kk-whiteboard__ink kk-whiteboard__ink--red"><path d="M288 108 L346 104"></path><path d="M288 146 L374 142"></path></g></svg>
<div class="kk-slide__text">
<h3 class="kk-slide__claim">Orchestrating containerd.</h3>
<p class="kk-slide__support"><code>kuke</code> and the web UI both talk to <code>kukeond</code>, a small daemon that drives containerd, CNI and cgroups to run your cells. No Docker or Kubernetes required.</p>
<p class="kk-slide__more"><a class="kk-more" href="concepts/client-and-daemon/">Learn more about kuke and kukeond</a></p>
</div>
</li>
</ol>
</div>
<div class="kk-whiteboard__tray" aria-hidden="true"><span></span><span></span><span></span><span></span><i></i></div>
<div class="kk-whiteboard__controls" hidden>
<button class="kk-whiteboard__ctl" type="button" data-kk-do="prev" aria-label="Previous slide"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M15 18l-6-6 6-6"></path></svg></button>
<button class="kk-whiteboard__ctl" type="button" data-kk-do="toggle" aria-label="Pause whiteboard"><svg class="kk-whiteboard__pause" viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" aria-hidden="true"><path d="M8 5v14M16 5v14"></path></svg><svg class="kk-whiteboard__play" viewBox="0 0 24 24" width="16" height="16" fill="currentColor" aria-hidden="true"><path d="M7 4.5v15l12.5-7.5z"></path></svg></button>
<span class="kk-whiteboard__dots"></span>
<button class="kk-whiteboard__ctl" type="button" data-kk-do="next" aria-label="Next slide"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M9 18l6-6-6-6"></path></svg></button>
</div>
</div>

</section>

<section class="kk-section kk-pair" markdown>

<p class="kk-label">Cell terminal</p>

## Terminals and agents, side by side

<p class="kk-section__lead">Organize your terminals, define your environments as code, collaborate with others, work alongside AI agents such as Claude Code and Codex, and transform repetitive tasks into automations.</p>

<div class="kk-pair__grid" markdown>

<figure class="kk-shot" markdown>

![A Debian Shell's terminal in the web UI: the kernel version, the OS release, the bash and apt versions and a listing of /usr/bin](assets/screenshots/cell-terminal-shell.png){ width="1144" height="852" loading="lazy" }

<figcaption markdown>**A terminal.** Each one is a cell with its own image, shell and tools. Close the browser and it keeps running.</figcaption>

</figure>

<figure class="kk-shot" markdown>

![A Claude Code agent's terminal in the web UI: it shows the test script it wrote for a word-count script and the test's output, PASS, above its input box](assets/screenshots/cell-terminal-claude.png){ width="1144" height="852" loading="lazy" }

<figcaption markdown>**An agent.** Claude Code, Codex and OpenCode, each in a cell of its own, beside your terminals.</figcaption>

</figure>

<figure class="kk-shot" markdown>

![A Codex agent's terminal in the web UI: it shows the unit test it wrote for a Celsius converter and the test's output, OK, above its input box and status line](assets/screenshots/cell-terminal-codex.png){ width="1144" height="852" loading="lazy" }

<figcaption markdown>**Another agent.** Codex, in its own cell, at work on its own task.</figcaption>

</figure>

</div>

</section>

<section class="kk-section kk-feature" markdown>

<div class="kk-feature__text" markdown>

<p class="kk-label">Configs</p>

## Environments as code and schedules

Blueprints and Configs are YAML, applied with `kuke apply -f` or edited in the web UI. A harness mode picks an interactive session or an unattended one-prompt run.

Set a cron schedule on a Config with `spec.schedule`. Each eligible run starts a fresh cell. If the previous scheduled cell is still active, Kukeon skips that run. [Check skipped runs and errors](use-cases/share-a-terminal.md#background-and-scheduled-work).

[Configs and schedules in the Web UI tour](web-ui/index.md#configs-and-schedules){ .kk-more }

</div>

<div class="kk-feature__media" markdown>

<figure class="kk-shot" markdown>

![A Config's page in the web UI showing its API document: the CellConfig's labels, its blueprint, its values and its cron schedule, and the schedule's status](assets/screenshots/config-document.png){ width="1144" height="774" loading="lazy" }

</figure>

<figure class="kk-shot" markdown>

![The Configs list under Manage: nine Configs with their scope, and one of them, docs-writer-claude-link-check, runs on the schedule 0 6 * * * with its next fire time](assets/screenshots/configs.png){ width="1144" height="482" loading="lazy" }

</figure>

</div>

</section>

<section class="kk-section kk-feature" markdown>

<div class="kk-feature__text" markdown>

<p class="kk-label">Teams</p>

## Collaboration

Several clients, people or agents, can attach to the same cell terminal at once and are told when others attach or detach. Agents and scripts can read a terminal's screen and type into it. There is no formal hand-over or lock.

Teams organize agent roles and tasks. Everyone shares one host: the web UI has one admin user and password, and there are no separate accounts or sharing permissions.

[Shared attach in the Web UI tour](web-ui/index.md#shared-attach){ .kk-more }

</div>

<div class="kk-feature__media" markdown>

<figure class="kk-shot" markdown>

![The Debian Shell's terminal in the web UI with the notice "another client attached · 2 attached" in the corner](assets/screenshots/shared-attach.png){ width="1160" height="852" loading="lazy" }

</figure>

<figure class="kk-shot" markdown>

![A team's page in the web UI: two roles, writer and reviewer, each with its harness and Config, and a task, writer / link-check, Scheduled at 0 6 * * * with its next and last fire times](assets/screenshots/team.png){ width="1144" height="431" loading="lazy" }

</figure>

</div>

</section>

<section class="kk-section kk-feature" markdown>

<div class="kk-feature__text" markdown>

<p class="kk-label">Majordomo</p>

## Majordomo

Majordomo is Kukeon's own assistant: it changes things only when you ask.

Its limits come from its instructions, not from a permission model. Its connection to kukeond can change runtime resources, authorization comes from your request, and there is no per-cell permission check: `kuke screenshot` and `kuke write` reach any attachable cell.

[Agents as operators in Vision](vision.md#agents-as-operators){ .kk-more }

</div>

<div class="kk-feature__media" markdown>

<figure class="kk-shot" markdown>

![The Majordomo page in Manage: a Configs table lists kuke-majordomo-claude and kuke-majordomo-codex with their harnesses, claude and codex, each Not enabled with an Enable button, and a link to Daemon › Health for the health sweeps](assets/screenshots/majordomo.png){ width="1144" height="341" loading="lazy" }

</figure>

</div>

</section>

<section class="kk-section kk-feature" markdown>

<div class="kk-feature__text" markdown>

<p class="kk-label">Replay</p>

## Persistence

Volumes and per-Config state volumes keep data and harness logins across cell restarts and re-creation. Terminals keep running when the browser disconnects; reconnect to resume.

Terminals are recorded as asciicast: `kuke log` prints them and the web UI replays them.

[Replay in the Web UI tour](web-ui/index.md#replay){ .kk-more }

</div>

<div class="kk-feature__media" markdown>

<figure class="kk-shot" markdown>

![Replay of the Claude Code agent's session inside its cell page in the web UI: a play button, a timeline at 3:22 of 3:37 with three runs marked, Download, Live and Close, a speed menu and Skip idle](assets/screenshots/replay.png){ width="1144" height="852" loading="lazy" }

</figure>

</div>

</section>

<section class="kk-section kk-native" markdown>

<p class="kk-label">Linux</p>

## Linux-native minimalism

<p class="kk-section__lead">Built on containerd and native Linux primitives, Kukeon embraces a minimalist, declarative and daemon-driven architecture that preserves the freedom, simplicity and versatility of Linux.</p>

<ul class="kk-facts" markdown>
<li markdown>**Native Linux primitives.** Realms, spaces and cells are backed by containerd namespaces, CNI networks and cgroups; inspect them with `ctr`, `ip link` and `ls /sys/fs/cgroup`.</li>
<li markdown>**No Docker or Kubernetes required.** `kukeond` is a small daemon over containerd, CNI and cgroups. `kuke` is the CLI, and `kuke serve` is the web UI.</li>
<li markdown>**Linux amd64 and arm64.** With cgroup v2, containerd and iptables.</li>
</ul>

<figure class="kk-shot kk-native__shot" markdown>

![A Kali Shell's terminal in the web UI: the same kernel as the Debian Shell, Kali's OS release, and its bash and apt versions](assets/screenshots/cell-terminal-kali.png){ width="1144" height="852" loading="lazy" }

<figcaption markdown>**Any image.** A Kali Shell beside the Debian one, on the same host and the same kernel.</figcaption>

</figure>

</section>

<section class="kk-section kk-start" markdown>

<p class="kk-label">Install</p>

## Quick start

<div class="kk-steps" role="list" markdown>

<div class="kk-step" role="listitem" markdown>

### Install

The installer checks the [prerequisites](install/prerequisites.md) and ends by printing the web UI's address and login. For the stable channel or a manual install, see [Install on Linux](install/install-linux.md).

<div class="kk-cmds" markdown>

```bash
curl -fsSL https://kukeon.io/install.sh | bash
```

</div>

</div>

<div class="kk-step" role="listitem" markdown>

### Open the web UI

Open `http://localhost:5129` and sign in. On a remote host, run `ssh -L 5129:localhost:5129 <host>` first. To print the login again:

<div class="kk-cmds" markdown>

```bash
kuke get secret web-ui-admin --realm kuke-system -o yaml
```

</div>

</div>

<div class="kk-step" role="listitem" markdown>

### Launch a terminal or an agent

For a terminal, choose **New** → **Shell**. For an agent, log in to Claude or Codex in **Get started**, then choose **New agent** there, or **New** → **Standalone agent**.

<div class="kk-cmds" markdown>

```bash
kuke run --image docker.io/library/debian:stable-slim
```

```bash
kuke create agent --harness claude -a
```

</div>

</div>

</div>

<div class="kk-actions" markdown>

[Read the docs](getting-started.md){ .kk-btn .kk-btn--primary }

</div>

</section>

<section class="kk-status" markdown>

<p markdown>**Pre-v1.** Manifests, CLI commands and daemon behavior can still change between minor releases. [![Current release](https://img.shields.io/github/v/release/eminwux/kukeon){ width="102" height="20" loading="lazy" }](https://github.com/eminwux/kukeon/releases) [What ships today](vision.md#what-ships-today)</p>

</section>
