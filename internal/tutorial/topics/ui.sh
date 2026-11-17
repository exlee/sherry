#!/usr/bin/env bash
# sherry tutorial: forms, links and HTML from `sherry ui`
#
# `sherry ui` inside a cell shows an element in the cell output. The browser
# sends forms, so requests use the browser session and cookies.

# %% sherry run %%
# run queues a cell; the sherry runners at the end run the queue.
__sherry_order=()
run() { __sherry_order+=("$@"); }

# %% cell query:
cell_query() {
# @text QUERY default="bash notebook"
# @option ENGINE options=ddg,wikipedia default=ddg
echo "query: $QUERY"
}
# %% cellend query: inputs=QUERY outputs=

# %% cell search-form:
cell_search_form() {
# A form opens its result in a new tab (mode=tab, the default).
case $ENGINE in
  ddg) sherry ui form target=https://duckduckgo.com/ submit=Search q="$QUERY" ;;
  wikipedia) sherry ui form target=https://en.wikipedia.org/w/index.php submit=Search search="$QUERY" ;;
esac
}
# %% cellend search-form: inputs=ENGINE,QUERY outputs=

# %% cell fetch-form:
cell_fetch_form() {
# mode=fetch sends the request with fetch() and shows the response here.
# The target must allow CORS. action=post sends a form body.
sherry ui form action=post mode=fetch target=https://httpbin.org/post title="POST with fetch" q="$QUERY"
}
# %% cellend fetch-form: inputs=QUERY outputs=

# %% cell links-and-html:
cell_links_and_html() {
sherry ui link "https://duckduckgo.com/?q=${QUERY// /+}" "Search for $QUERY"
sherry ui html "<h3>HTML output</h3><p>Rendered in a sandboxed frame.</p>"
}
# %% cellend links-and-html: inputs=QUERY outputs=

# %% cell output-modes:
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
# %% cellend output-modes: inputs=ENGINE,QUERY outputs=

# %% main:
[ -n "${QUERY+set}" ] || QUERY='bash notebook'
export QUERY
[ -n "${ENGINE+set}" ] || ENGINE=ddg
export ENGINE
run query
run search-form
run fetch-form
run links-and-html
run output-modes

# %% sherry runners %%
declare -A CELL=() 2>/dev/null || true
__sherry_last=
__sherry_queue=()
__sherry_try() {
  local __sherry_fn= __sherry_key= __sherry_kind= __sherry_in= __sherry_cond= __sherry_pre= __sherry_v __sherry_out __sherry_rc
  __sherry_meta "$1" || { printf 'sherry: no cell %s\n' "$1" >&2; return 1; }
  [[ -z $__sherry_pre ]] || eval "$__sherry_pre"
  for __sherry_v in $__sherry_in; do
    [[ -n ${!__sherry_v+set} ]] || { __sherry_wait=1; return 0; }
  done
  if [[ -n $__sherry_cond ]] && ! ( eval "$__sherry_cond" ); then __sherry_last=; return 0; fi
  if [[ $__sherry_kind == pty ]]; then __sherry_last=; "$__sherry_fn"; return; fi
  __sherry_out=$(mktemp) || return
  : "$__sherry_last"; "$__sherry_fn" > >(tee "$__sherry_out"); __sherry_rc=$?
  [[ -z ${!-} ]] || wait "$!" 2>/dev/null
  __sherry_last=$(<"$__sherry_out")
  rm -f "$__sherry_out"
  [[ -z $__sherry_key || ${BASH_VERSINFO[0]} -lt 4 ]] || CELL[$__sherry_key]=$__sherry_last
  return "$__sherry_rc"
}
__sherry_run() {
  local __sherry_rc __sherry_more=1 __sherry_n
  __sherry_wait=
  __sherry_try "$1"; __sherry_rc=$?
  if [[ -n $__sherry_wait ]]; then __sherry_queue+=("$1"); return 0; fi
  while [[ -n $__sherry_more && ${#__sherry_queue[@]} -gt 0 ]]; do
    __sherry_more=
    set -- "${__sherry_queue[@]}"
    __sherry_queue=()
    for __sherry_n; do
      __sherry_wait=
      __sherry_try "$__sherry_n"
      if [[ -n $__sherry_wait ]]; then __sherry_queue+=("$__sherry_n"); else __sherry_more=1; fi
    done
  done
  return "$__sherry_rc"
}
__sherry_end() {
  local __sherry_n __sherry_fn= __sherry_key= __sherry_kind= __sherry_in= __sherry_cond= __sherry_pre= __sherry_v __sherry_miss
  [[ ${#__sherry_queue[@]} -gt 0 ]] || return 0
  for __sherry_n in "${__sherry_queue[@]}"; do
    __sherry_meta "$__sherry_n"
    __sherry_miss=
    for __sherry_v in $__sherry_in; do [[ -n ${!__sherry_v+set} ]] || __sherry_miss+=" $__sherry_v"; done
    printf 'sherry: cell %s waits for%s\n' "$__sherry_n" "$__sherry_miss" >&2
  done
  return 1
}
__sherry_main() {
  local __sherry_n
  for __sherry_n in ${__sherry_order[@]+"${__sherry_order[@]}"}; do __sherry_run "$__sherry_n"; done
  __sherry_end
}
__sherry_meta() {
  case $1 in
    query) __sherry_fn=cell_query __sherry_key=query __sherry_kind=cell __sherry_in=QUERY __sherry_cond='' __sherry_pre='' ;;
    search-form) __sherry_fn=cell_search_form __sherry_key=search-form __sherry_kind=cell __sherry_in='ENGINE QUERY' __sherry_cond='' __sherry_pre='' ;;
    fetch-form) __sherry_fn=cell_fetch_form __sherry_key=fetch-form __sherry_kind=cell __sherry_in=QUERY __sherry_cond='' __sherry_pre='' ;;
    links-and-html) __sherry_fn=cell_links_and_html __sherry_key=links-and-html __sherry_kind=cell __sherry_in=QUERY __sherry_cond='' __sherry_pre='' ;;
    output-modes) __sherry_fn=cell_output_modes __sherry_key=output-modes __sherry_kind=cell __sherry_in='ENGINE QUERY' __sherry_cond='' __sherry_pre='' ;;
    *) return 1 ;;
  esac
}
__sherry_main
