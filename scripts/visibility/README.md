# Monthly search visibility check

Use Node 22 or later from the repository root. No package installation or credentials are required.

```sh
node scripts/visibility/track.mjs start
node scripts/visibility/track.mjs summary
node --test scripts/visibility/track.test.mjs
```

Run `start` once per review. It prints the path of a new private JSON file in `~/.local/state/ci-kit/visibility/`. Keep this file outside the repository. The command reads the public www.ci-kit.com sitemap and checks each URL for HTTP 200 and a single matching canonical link. It follows no redirects. Use `start --offline` to skip those requests. A healthy page can still be absent from search results. Check index coverage separately in [Google Search Console](https://search.google.com/search-console) and [Bing Webmaster Tools](https://www.bing.com/webmasters).

## Record an observation

Edit the new file locally. Run the same six unbranded questions in fresh sessions across ChatGPT, Claude, Perplexity and Google AI search. Keep language, region and search mode consistent. Record the date, product modes and any differences in `context`. Avoid personal data, account links and raw chat histories. This script never queries AI services.

- Leave unobserved fields as `null`. If an engine gives no answer, keep the entire row unknown and explain why in `notes`.
- Set `mentioned` and `recommended` to `true` or `false`. Only record a positive recommendation or an accuracy label when `mentioned` is true. A tool list can mention ci-kit without recommending it.
- Put public source URLs supporting a ci-kit claim in `citations`, and other tools recommended by the answer in `competitors`. Use arrays of strings. Use `[]` for an observed answer with none.
- For claims about ci-kit, compare the answer with versioned documentation. Record `accurate`, `mixed` or `inaccurate` in `accuracy`, or leave it unknown if there is no claim to evaluate. Note the claim and evidence in `notes`.
- Add verified public third-party coverage to `independentReferences`. Exclude project-owned pages and promotional posts. The tracker rejects known project URLs and counts links to sections of one page once. Use `[]` only after checking.
- Optionally add Google and Bing clicks and impressions for the same complete month. Set `metrics.period` to `YYYY-MM` and use nonnegative integers for counts. These are site-wide search totals. They do not measure AI referrals.

## Compare months

`summary` shows the two newest files, newest first. To compare specific snapshots, run `node scripts/visibility/track.mjs summary /path/to/current.json /path/to/previous.json`. Each fraction uses only known observations for that field. The last section compares only fields measured for the same engine and question in both snapshots. For example, `mentions +1 of 4` means one more mention across four comparable answers. The two unpaired questions do not affect that change. Check mixed or incorrect answers against their cited pages and record any changes to the site or engine that might explain shifts.
