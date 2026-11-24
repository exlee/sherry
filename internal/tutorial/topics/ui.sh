#!/usr/bin/env bash
# sherry tutorial: forms, links and HTML from `sherry ui`
#
# `sherry ui` inside a cell shows an element in the cell output. The browser
# sends forms, so requests use the browser session and cookies.

### query:
[ -n "${QUERY+set}" ] || QUERY='bash notebook'
export QUERY
[ -n "${ENGINE+set}" ] || ENGINE=ddg
export ENGINE
if [[ -z ${QUERY+set} ]]; then
  echo 'sherry: cell query waits for QUERY' >&2
else
# @text QUERY default="bash notebook"
# @option ENGINE options=ddg,wikipedia default=ddg
echo "query: $QUERY"
fi
##/ inputs=QUERY outputs=

### search-form:
if [[ -z ${ENGINE+set} || -z ${QUERY+set} ]]; then
  echo 'sherry: cell search-form waits for ENGINE QUERY' >&2
else
# A form opens its result in a new tab (mode=tab, the default).
case $ENGINE in
  ddg) sherry ui form target=https://duckduckgo.com/ submit=Search q="$QUERY" ;;
  wikipedia) sherry ui form target=https://en.wikipedia.org/w/index.php submit=Search search="$QUERY" ;;
esac
fi
##/ inputs=ENGINE,QUERY outputs=

### fetch-form:
if [[ -z ${QUERY+set} ]]; then
  echo 'sherry: cell fetch-form waits for QUERY' >&2
else
# mode=fetch sends the request with fetch() and shows the response here.
# The target must allow CORS. action=post sends a form body.
sherry ui form action=post mode=fetch target=https://httpbin.org/post title="POST with fetch" q="$QUERY"
fi
##/ inputs=QUERY outputs=

### links-and-html:
if [[ -z ${QUERY+set} ]]; then
  echo 'sherry: cell links-and-html waits for QUERY' >&2
else
sherry ui link "https://duckduckgo.com/?q=${QUERY// /+}" "Search for $QUERY"
sherry ui html "<h3>HTML output</h3><p>Rendered in a sandboxed frame.</p>"
fi
##/ inputs=QUERY outputs=

### output-modes:
if [[ -z ${ENGINE+set} || -z ${QUERY+set} ]]; then
  echo 'sherry: cell output-modes waits for ENGINE QUERY' >&2
else
# A line `%% output: MODE` renders the rest of stdout as text, markdown,
# html, json or csv. `sherry render MODE` prints the line and then standard
# input, or its arguments.
echo "%% output: markdown"
echo "## Results for *$QUERY*"
echo "- rendered as **markdown**"
printf '{"query":"%s","engine":"%s","tags":["a","b"]}\n' "$QUERY" "$ENGINE" | sherry render json
echo "Back in **markdown**: the JSON block ended at its \`%% JSONEND\` line."
printf 'engine,query\n%s,"%s"\n' "$ENGINE" "$QUERY" | sherry render csv
fi
##/ inputs=ENGINE,QUERY outputs=
