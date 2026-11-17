#!/usr/bin/env bash
# sherry tutorial: forms, links and HTML from `sherry ui`
#
# `sherry ui` inside a cell shows an element in the cell output. The browser
# sends forms, so requests use the browser session and cookies.

# %% cell: query
cell_query() {
# @text QUERY default="bash notebook"
# @select ENGINE options=ddg,wikipedia default=ddg
echo "query: $QUERY"
}

# %% cell: search-form
cell_search_form() {
# A form opens its result in a new tab (mode=tab, the default).
case $ENGINE in
  ddg) sherry ui form target=https://duckduckgo.com/ submit=Search q="$QUERY" ;;
  wikipedia) sherry ui form target=https://en.wikipedia.org/w/index.php submit=Search search="$QUERY" ;;
esac
}

# %% cell: fetch-form
cell_fetch_form() {
# mode=fetch sends the request with fetch() and shows the response here.
# The target must allow CORS. action=post sends a form body.
sherry ui form action=post mode=fetch target=https://httpbin.org/post title="POST with fetch" q="$QUERY"
}

# %% cell: links-and-html
cell_links_and_html() {
sherry ui link "https://duckduckgo.com/?q=${QUERY// /+}" "Search for $QUERY"
sherry ui html "<h3>HTML output</h3><p>Rendered in a sandboxed frame.</p>"
}

# %% cell: ask
cell_ask() {
# text_input prints the name of the variable that holds the typed value.
RESULT=$(sherry ui text_input label=Result placeholder="Insert result" default=1)
}

# %% cell: result
cell_result() {
# Typing in the input reruns this cell.
echo "result: ${!RESULT}"
}

# %% cell: output-modes
cell_output_modes() {
# A line `%% output: MODE` renders the rest of stdout as text, markdown,
# html, json or csv. `sherry render MODE` prints the line and then standard
# input, or its arguments.
echo "%% output: markdown"
echo "## Results for *$QUERY*"
echo "- rendered as **markdown**"
printf '{"query":"%s","engine":"%s","tags":["a","b"]}\n' "$QUERY" "$ENGINE" | sherry render json
echo "Back in **markdown**: the JSON block ended at its \`%% JSONEND\` line."
printf 'engine,query\n%s,"%s"\n' "$ENGINE" "$QUERY" | sherry render csv
}

# %% main:
[ -n "${QUERY+set}" ] || QUERY='bash notebook'
export QUERY
[ -n "${ENGINE+set}" ] || ENGINE=ddg
export ENGINE
cell_query
cell_search_form
cell_fetch_form
cell_links_and_html
cell_ask
cell_result
cell_output_modes
