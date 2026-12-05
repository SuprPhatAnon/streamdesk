'use strict';
// The server owns deadlines, accepted guesses and winners. This renderer never chooses a target.
function createNumberGame(root){
 let state=null,offset=0;
 const make=(tag,cls,text)=>{const node=document.createElement(tag);node.className=cls;if(text!==undefined)node.textContent=text;return node};
 const header=make('div','number-game-header'),title=make('h2','','Guess the number'),timer=make('strong','number-game-timer');header.append(title,timer);
 const help=make('p','number-game-help'),result=make('p','number-game-result'),plot=make('div','number-game-plot'),line=make('div','number-game-line'),ticks=make('div','number-game-ticks'),points=make('div','number-game-points'),labels=make('div','number-game-labels'),footer=make('p','number-game-footer');plot.append(line,ticks,points,labels);root.replaceChildren(header,help,result,plot,footer);
 function drawLabels(){
  const scrollTop=labels.scrollTop;
  labels.replaceChildren();if(!state?.visible)return;
  const guesses=[...(state.guesses||[])].sort((a,b)=>a.order-b.order||a.id.localeCompare(b.id)),width=labels.clientWidth||900,labelWidth=Math.min(135,width/2),placed=[];
  for(const g of guesses){
   const x=g.value/(state.limit-1)*width,left=Math.max(0,Math.min(width-labelWidth,x-labelWidth/2));
   // Every overlapping older guess stays above this one, including chains of nearby guesses.
   const row=placed.reduce((next,other)=>left<other.left+labelWidth+6&&left+labelWidth+6>other.left?Math.max(next,other.row+1):next,0);
   placed.push({left,row});
   const label=make('div','number-game-guess',`${g.name} · ${g.value}`);label.dataset.guessId=g.id;label.style.left=`${left}px`;label.style.top=`${row*29}px`;label.style.width=`${labelWidth}px`;label.title=label.textContent;
   if(state.winner?.id===g.id)label.classList.add('winner');
   labels.append(label);
  }
  labels.scrollTop=scrollTop;
  footer.textContent=`${guesses.length} ${guesses.length===1?'chatter':'chatters'} · Closest wins · Ties: earliest current guess${placed.some(g=>g.row>=6)?' · Scroll names for more guesses':''}`;
 }
 function update(next,serverOffset=0){
  if(state?.endsAt!==next?.endsAt)labels.scrollTop=0;state=next;offset=serverOffset;root.hidden=!state?.visible;if(root.hidden)return;
  help.textContent=state.finished?'Round complete. Thanks for playing!':`Type a whole number from 0 to ${state.limit-1} in chat. Send another number to change your guess.`;
  result.hidden=!state.finished;
  result.textContent=state.finished?(state.winner?`${state.winner.name} wins with ${state.winner.value}! The number was ${state.target}.`:`The number was ${state.target}. No guesses this round.`):'';
  if(state.finished&&state.winnerWins){const wins=state.winnerWins;result.textContent+=` Wins: ${wins.hasStream?`${wins.stream} this stream · `:''}${wins.total} total.`;}
  points.replaceChildren();ticks.replaceChildren();
  for(let i=0;i<=4;i++){const n=Math.round((state.limit-1)*i/4);if([...ticks.children].some(t=>t.textContent===String(n)))continue;const tick=make('span','',String(n));tick.style.left=`${n/(state.limit-1)*100}%`;ticks.append(tick)}
  for(const g of state.guesses||[]){const dot=make('span','number-game-dot');dot.style.left=`${g.value/(state.limit-1)*100}%`;dot.dataset.id=g.id;dot.dataset.value=g.value;dot.title=`${g.name}: ${g.value}`;if(state.winner?.id===g.id)dot.classList.add('winner');points.append(dot)}
  if(state.finished&&Number.isInteger(state.target)){const target=make('span','number-game-target');target.style.left=`${state.target/(state.limit-1)*100}%`;target.title=`Answer: ${state.target}`;points.append(target)}
  drawLabels();clock();
 }
 function clock(){if(!state?.visible)return;const seconds=Math.max(0,Math.ceil((Date.parse(state.endsAt)-Date.now()-offset)/1000));timer.textContent=state.finished?'RESULT':seconds?`${Math.floor(seconds/60)}:${String(seconds%60).padStart(2,'0')}`:'Time’s up'}

 setInterval(clock,250);new ResizeObserver(drawLabels).observe(root);
 return {update};
}
const numberGame=createNumberGame(document.getElementById('number-game'));
