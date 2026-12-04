# #152: First visible text measurement

The measurement-only probe sends three fixed synthetic tasks to CommandCode
using DeepSeek V4.1 Flash, low effort, and SSE. It records the elapsed time
from just before the HTTPS request to the first non-whitespace visible text
delta, then to the terminal stream event. Connection setup is included; role,
reasoning, usage and heartbeat frames do not count as first text. It measures
potential display latency for this transport, not existing TUI render time.
The probe does not execute tools or read local sessions. It retains no prompts
other than the fixed fixtures, no response bodies, and no credentials.

Five requests per task, rotating task order; no retries or redirects. The
predeclared decision statistic is the median of all 15 valid per-run ratios
(first text / total). Also report each task's median. Below 20%: do not pursue
streaming; above 20%: document a design without implementing it. Exactly 20%,
missing rows or invalid measurements: no decision from this matrix.

Offline check:

~~~sh
python3 -B docs/measurements/152-first-text/test_probe.py
~~~

Live runs require prior provider authorization and the credential in the
environment; one invocation makes at most 15 potentially billable requests.

Reproduce only after obtaining authorization:

~~~sh
NEO_152_LIVE=1 python3 -B docs/measurements/152-first-text/probe.py /tmp/neo-152-new.csv
~~~

## Results and decision

[Per-run CSV](runs.csv): 15/15 complete streams. The median of the 15
first-text shares was **87.7%**, above the 20% threshold. The result calls for
[a design](design.md), not a production change.

| Task | Valid | Median first visible text (ms) | Median total (ms) | Median per-run first-text share |
| --- | ---: | ---: | ---: | ---: |
| Short | 5/5 | 2,021 | 2,025 | 99.8% |
| Review | 5/5 | 4,296 | 5,106 | 87.5% |
| Long | 5/5 | 10,889 | 12,415 | 83.4% |

Streaming does not shorten the wait before the first visible fragment. After
that fragment, median remaining time was 4 ms, 690 ms, and 2,173 ms respectively
(computed per run). These are opportunities for earlier display on this SSE
path, not measured gains versus Neo. The probe has no paired non-streaming arm,
Neo rendering, tools, compaction, or established cache state; it measures one
provider/model/effort on a small synthetic sample. It does not attribute the
initial delay to server reasoning, network, or buffering.
