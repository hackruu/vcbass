#!/bin/sh
# vcbass mixer v3 — правит $CTL (по умолчанию /tmp/vcbass.ctl, путь можно
# переопределить переменной окружения CTL) И сам чинит маршрут:
# модуль загружен, vcbass = default sink, все media-потоки на vcbass.
# v3: состояние перечитывается из файла перед КАЖДЫМ промптом (и после
# route), поэтому значения, изменённые с веб-страницы, появляются в промпте
# сразу; save() пишет все восемь ключей поверх свежего состояния и больше
# не затирает параллельные правки внешнего процесса.
CTL=${CTL:-/tmp/vcbass.ctl}

read_ctl(){
  bass=9; mid=0; treble=0; limit=-1; enable=1
  f_low=90; f_mid=280; f_high=8000
  [ -f "$CTL" ] && while read line; do
    k=${line%%=*}; v=${line#*=}
    case $k in
      bass) bass=$v;; mid) mid=$v;; treble) treble=$v;;
      limit) limit=$v;; enable) enable=$v;;
      f_low) f_low=$v;; f_mid) f_mid=$v;; f_high) f_high=$v;;
    esac
  done < "$CTL"
}
save(){ printf 'bass=%s\nmid=%s\ntreble=%s\nlimit=%s\nenable=%s\nf_low=%s\nf_mid=%s\nf_high=%s\n' \
  "$bass" "$mid" "$treble" "$limit" "$enable" "$f_low" "$f_mid" "$f_high" > "$CTL"; }
route(){
  # модуль, если его сняли (ребут/откат)
  pactl list short sinks | grep -q "vcbass" || \
    pactl load-module module-ladspa-sink plugin=vcbass label=vcbass \
      sink_name=vcbass sink_master=master control=0,0,0,-1,1 >/dev/null
  # новые потоки — сразу к нам
  pactl set-default-sink vcbass 2>/dev/null
  # а блудные (radio переподключился на master) — вернуть (без awk: не везде есть)
  d=$(pactl list short sinks | grep vcbass | head -1 | cut -f1)
  pactl list short sink-inputs | grep protocol-native | while read i s rest; do
    [ -n "$d" ] && [ "$s" != "$d" ] && pactl move-sink-input "$i" "$d" 2>/dev/null
  done
}
route
echo "vcbass mixer v3 (маршрут проверен; правки с веб-страницы видны в промпте сразу). Команды:"
echo "  b|m|t <дБ>  бас/середина/верх   l <дБ>  лимитер"
echo "  on | off    А/Б сравнение       r       починить маршрут принудительно"
echo "  1|2|3       пресеты тихо/средне/громко   s  показать файл   q  выход"
while :; do
  read_ctl   # свежее состояние перед каждой вставкой промпта (правка с веб-страницы)
  printf '[b%s m%s t%s l%s %s] > ' "$bass" "$mid" "$treble" "$limit" "$enable"
  read line || { echo; break; }
  c=${line%% *}; arg=${line#* }; [ "$arg" = "$line" ] && arg=
  case $c in
    b) bass=$arg;; m) mid=$arg;; t) treble=$arg;; l) limit=$arg;;
    on) enable=1;; off) enable=0;;
    r) route; read_ctl; continue;;
    s) cat "$CTL" 2>/dev/null; continue;;
    1) bass=9; mid=0; treble=0; limit=-1; enable=1; f_low=90; f_mid=280; f_high=8000;;
    2) bass=6; mid=0; treble=0; limit=-1; enable=1; f_low=90; f_mid=280; f_high=8000;;
    3) bass=3; mid=-1; treble=0; limit=-1; enable=1; f_low=90; f_mid=280; f_high=8000;;
    q|Q) break;;
    "") continue;;
    *) echo "? b|m|t|l|on|off|r|1|2|3|s|q"; continue;;
  esac
  save; route
done
save
