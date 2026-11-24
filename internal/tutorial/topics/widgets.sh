#!/usr/bin/env bash
# sherry tutorial: input widgets and the cells that rerun when they change
#
# A "# @type NAME key=value" line declares a widget. The value is exported
# as $NAME to every cell. Changing a widget reruns the cells that read it.

### inputs:
[ -n "${COUNT+set}" ] || COUNT=5
export COUNT
[ -n "${SCALE+set}" ] || SCALE=1.5
export SCALE
[ -n "${NAME+set}" ] || NAME=sherry
export NAME
[ -n "${NOTE+set}" ] || NOTE='multi-line text'
export NOTE
[ -n "${COLOR+set}" ] || COLOR=green
export COLOR
[ -n "${LOUD+set}" ] || LOUD=false
export LOUD
if [[ -z ${COLOR+set} || -z ${COUNT+set} || -z ${LOUD+set} || -z ${NAME+set} || -z ${SCALE+set} ]]; then
  echo 'sherry: cell inputs waits for COLOR COUNT LOUD NAME SCALE' >&2
else
# @slider   COUNT  min=1 max=20 step=1 default=5 label="How many"
# @number   SCALE  min=0 max=10 step=0.5 default=1.5
# @text     NAME   default="sherry"
# @textarea NOTE   default="multi-line text"
# @option   COLOR  options="red=Red,green=Green,blue=Blue" default=green
# @checkbox LOUD   default=false
echo "COUNT=$COUNT SCALE=$SCALE NAME=$NAME COLOR=$COLOR LOUD=$LOUD"
fi
##/ inputs=COLOR,COUNT,LOUD,NAME,SCALE outputs=

### uses-count:
if [[ -z ${COUNT+set} ]]; then
  echo 'sherry: cell uses-count waits for COUNT' >&2
else
# Reads COUNT: moving the slider reruns this cell.
seq -s ' ' "$COUNT"
fi
##/ inputs=COUNT outputs=

### uses-flag:
if [[ -z ${COLOR+set} || -z ${LOUD+set} || -z ${NAME+set} ]]; then
  echo 'sherry: cell uses-flag waits for COLOR LOUD NAME' >&2
else
# A checkbox is "true" or "false", so it works as a command.
if $LOUD; then echo "${NAME^^} IN ${COLOR^^}"; else echo "$NAME in $COLOR"; fi
fi
##/ inputs=COLOR,LOUD,NAME outputs=

### derived:
if [[ -z ${COUNT+set} || -z ${SCALE+set} ]]; then
  echo 'sherry: cell derived waits for COUNT SCALE' >&2
else
# Outputs chain: TOTAL changes when COUNT or SCALE changes, and the next
# cell reruns because it reads TOTAL.
TOTAL=$(echo "$COUNT * $SCALE" | bc)
fi
##/ inputs=COUNT,SCALE outputs=TOTAL

### uses-derived:
if [[ -z ${TOTAL+set} ]]; then
  echo 'sherry: cell uses-derived waits for TOTAL' >&2
else
echo "total: $TOTAL"
fi
##/ inputs=TOTAL outputs=

### picks:
[ -n "${BOLD+set}" ] || BOLD=true
export BOLD
[ -n "${SIZE+set}" ] || SIZE=m
export SIZE
[ -n "${TOPPINGS+set}" ] || TOPPINGS=cheese,olive
export TOPPINGS
if [[ -z ${BOLD+set} || -z ${SIZE+set} || -z ${TOPPINGS+set} ]]; then
  echo 'sherry: cell picks waits for BOLD SIZE TOPPINGS' >&2
else
# options= takes "value=Label" items. search= adds a search box.
# A multiselect value joins the picked values with commas.
# @toggle      BOLD     default=true label="Bold"
# @radio       SIZE     options="s=Small,m=Medium,l=Large" default=m
# @multiselect TOPPINGS options="cheese=Cheese,ham=Ham,olive=Olives,pepper=Peppers,onion=Onions" default=cheese,olive search=on label="Toppings"
echo "size=$SIZE toppings=$TOPPINGS bold=$BOLD"
fi
##/ inputs=BOLD,SIZE,TOPPINGS outputs=

### choices:
FRUITS="apple,pear,plum"
##/ inputs= outputs=FRUITS

### pick:
[ -n "${FRUIT+set}" ] || FRUIT="${FRUITS%%,*}"
export FRUIT
[ -n "${AMOUNT+set}" ] || AMOUNT=1
export AMOUNT
if [[ -z ${AMOUNT+set} || -z ${FRUIT+set} ]]; then
  echo 'sherry: cell pick waits for AMOUNT FRUIT' >&2
else
# Attribute values can read variables: FRUITS comes from the cell above.
# Changing FRUITS updates the options and reruns this cell.
# validate= is bash code that checks a new value. A failing exit status
# rejects the value, and the output shows under the widget.
# @option FRUIT  options="$FRUITS" default="${FRUITS%%,*}" label="Fruit"
# @text   AMOUNT label="Amount" placeholder="a whole number" default=1 validate='[[ $AMOUNT =~ ^[0-9]+$ ]] || { echo "$AMOUNT is not a whole number"; false; }'
echo "result: $AMOUNT x $FRUIT"
fi
##/ inputs=AMOUNT,FRUIT outputs=
