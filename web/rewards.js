"use strict";
function rewardNotice(text,error=false) {
 const el=document.getElementById("reward-management-notice");
 el.textContent=text;el.classList.toggle("error",error);
}
function rewardEditor(reward,save) {
 const form=node("form","reward-editor"),inputs={};
 const fields=[
 ["title","Title","text",reward.title||"",45],
 ["cost","Cost","number",reward.cost||1],
 ["prompt","Prompt","text",reward.prompt||"",200],
 ["background_color","Background color","color",reward.background_color||"#9146ff"],
 ["is_user_input_required","Require viewer input","checkbox",reward.is_user_input_required||false],
 ["should_redemptions_skip_request_queue","Automatically fulfill redemptions","checkbox",reward.should_redemptions_skip_request_queue||false],
 ["is_max_per_stream_enabled","Limit redemptions per stream","checkbox",reward.max_per_stream_setting?.is_enabled||false],
 ["max_per_stream","Maximum per stream","number",reward.max_per_stream_setting?.max_per_stream||1],
 ["is_max_per_user_per_stream_enabled","Limit redemptions per viewer per stream","checkbox",reward.max_per_user_per_stream_setting?.is_enabled||false],
 ["max_per_user_per_stream","Maximum per viewer","number",reward.max_per_user_per_stream_setting?.max_per_user_per_stream||1],
 ["is_global_cooldown_enabled","Enable cooldown","checkbox",reward.global_cooldown_setting?.is_enabled||false],
 ["global_cooldown_seconds","Cooldown seconds","number",reward.global_cooldown_setting?.global_cooldown_seconds||60]
 ];
 for(const [key,title,type,value,max] of fields){
  const label=node("label","",title),input=node("input");input.type=type;input.name=key;
  if(type==="checkbox")input.checked=value;else input.value=value;
  if(max)input.maxLength=max;
  if(type==="number"){input.min=1;input.max=key==="global_cooldown_seconds"?604800:2147483647;input.step=1}
  if(["title","cost"].includes(key))input.required=true;
  label.append(input);form.append(label);inputs[key]=input;
 }
 const button=node("button","primary",reward.id?"Save reward details":"Create disabled reward");button.type="submit";form.append(button);
 form.onsubmit=async event=>{
  event.preventDefault();button.disabled=true;
  const body={};for(const [key,input] of Object.entries(inputs))body[key]=input.type==="checkbox"?input.checked:input.type==="number"?Number(input.value):input.value;
  try{await save(body);rewardNotice(reward.id?"Reward details saved.":"Reward created disabled. Enable it when ready.");await loadManagedRewards();}catch(e){rewardNotice(e.message,true)}finally{button.disabled=false}
 };
 return form;
}
async function loadManagedRewards(){
 const button=document.getElementById("refresh-managed-rewards");button.disabled=true;
 try{
  const {data=[]}=await api("/api/twitch/rewards");
  const list=document.getElementById("managed-reward-list");list.replaceChildren();
  if(!data.length)list.append(node("p","hint","No rewards yet. Create one above."));
  for(const reward of data){
   const card=node("article","managed-reward");card.dataset.rewardId=reward.id;
   card.append(node("h3","",reward.title),node("p","hint",`${reward.cost} points · ${reward.is_enabled?"Enabled":"Disabled"}${reward.is_paused?" · Paused":""} · ${reward.manageable?"Managed by Streamdesk":"Managed in Twitch"}`));
   const actions=node("div","reward-actions");
   const action=(label,handler)=>{
    const b=node("button","",label);b.type="button";b.onclick=async()=>{
     b.disabled=true;try{await handler();await loadManagedRewards()}catch(e){rewardNotice(e.message,true)}finally{b.disabled=false}
    };actions.append(b);
   };
   if(reward.manageable){
    if(reward.automatic)card.append(node("p","hint","Availability follows an automatic game group."));
    if(!reward.automatic) action(reward.is_enabled?"Disable reward":"Enable reward",async()=>{
     await api("/api/twitch/rewards/"+encodeURIComponent(reward.id),"PATCH",{is_enabled:!reward.is_enabled});
     rewardNotice(reward.is_enabled?"Reward disabled on Twitch.":"Reward enabled on Twitch.");
    });
    action(reward.is_paused?"Resume redemptions":"Pause redemptions",async()=>{
     await api("/api/twitch/rewards/"+encodeURIComponent(reward.id),"PATCH",{is_paused:!reward.is_paused});
     rewardNotice(reward.is_paused?"Redemptions resumed.":"Redemptions paused.");
    });
    const edit=node("details");edit.append(node("summary","","Edit reward"),rewardEditor(reward,body=>api("/api/twitch/rewards/"+encodeURIComponent(reward.id),"PATCH",body)));card.append(edit);
    if(reward.copiedFrom)card.append(node("p","hint","Replacement reward: disable its original in Twitch before enabling this copy. It has a new ID; local actions and check-in totals are preserved."));
   }else if(reward.replacementId){
    card.append(node("p","hint","A Streamdesk replacement already exists. Disable this original in your Twitch Creator Dashboard."));
   }else{
    action("Create managed copy",async()=>{
     if(dirty)throw new Error("Save your local alert changes before copying a reward.");
     await api("/api/twitch/rewards/copy","POST",{id:reward.id});
     const state=await api("/api/state");settings=state.settings;checkins=state.checkins;renderSettings();
     rewardNotice("Disabled replacement created. Disable the original in Twitch, then enable the replacement here. Custom images cannot be copied by the API.");
    });
   }
   card.append(actions);list.append(card);
  }
  await loadRewardGroups(data);
 }catch(e){rewardNotice("Could not load rewards. "+e.message,true)}finally{button.disabled=false}
}
document.getElementById("refresh-managed-rewards").onclick=loadManagedRewards;
document.getElementById("create-reward-editor").append(rewardEditor({},body=>api("/api/twitch/rewards","POST",{...body,is_enabled:false})));

function renderRewardGroupStatus(status) {
 document.getElementById("reward-group-status").textContent=status.error || (status.gameName?"Current Twitch category: "+status.gameName:"Automatic groups will follow your Twitch category.");
}
function rewardGroupEditor(group,rewards) {
 const form=node("form","reward-group-editor");
 const searchLabel=node("label","","Find Twitch game/category"),query=node("input");query.type="search";query.value=group.gameName||"";query.setAttribute("aria-label","Find Twitch game/category");searchLabel.append(query);
 const search=node("button","","Search categories");search.type="button";
 const category=node("select");category.required=true;category.setAttribute("aria-label","Group category");
 if(group.gameId){const opt=node("option","",group.gameName);opt.value=group.gameId;category.append(opt)}
 else {const opt=node("option","","Choose a category");opt.value="";category.append(opt)}
 search.onclick=async()=>{
  search.disabled=true;
  try{const {data=[]}=await api("/api/twitch/categories?query="+encodeURIComponent(query.value));category.replaceChildren();for(const game of data){const opt=node("option","",game.name);opt.value=game.id;category.append(opt)}if(!data.length)rewardNotice("No matching categories found.",true)}
  catch(e){rewardNotice(e.message,true)}finally{search.disabled=false}
 };
 const autoLabel=node("label","","Automatically follow category"),automatic=node("input");automatic.type="checkbox";automatic.checked=group.automatic!==false;autoLabel.append(automatic);
 const picks=node("fieldset"),legend=node("legend","","Managed rewards");picks.append(legend);
 const inputs=[];
 for(const reward of rewards.filter(r=>r.manageable)){
  const label=node("label","",reward.title),input=node("input");input.type="checkbox";input.value=reward.id;input.checked=(group.rewardIds||[]).includes(reward.id);label.prepend(input);picks.append(label);inputs.push(input)
 }
 if(!inputs.length)picks.append(node("p","hint","Create or copy a managed reward first."));
 const save=node("button","primary",group.id?"Save game group":"Create game group");save.type="submit";
 form.append(searchLabel,search,category,autoLabel,picks,save);
 form.onsubmit=async event=>{
  event.preventDefault();save.disabled=true;
  try{
   await api("/api/reward-groups","POST",{id:group.id||"",gameId:category.value,gameName:"",rewardIds:inputs.filter(i=>i.checked).map(i=>i.value),automatic:automatic.checked});
   rewardNotice("Game group saved. Availability updates automatically, including while offline.");await loadManagedRewards();
  }catch(e){rewardNotice(e.message,true)}finally{save.disabled=false}
 };
 return form;
}
async function loadRewardGroups(rewards){
 const {groups=[],status={}}=await api("/api/reward-groups");renderRewardGroupStatus(status);
 const list=document.getElementById("reward-group-list");list.replaceChildren();
 for(const group of groups){
  const details=node("details");details.append(node("summary","",group.gameName+" · "+group.rewardIds.length+" rewards"+(group.automatic?" · automatic":" · manual")),rewardGroupEditor(group,rewards));
  const remove=node("button","","Remove group");remove.type="button";remove.onclick=async()=>{
   remove.disabled=true;try{await api("/api/reward-groups/"+encodeURIComponent(group.id),"DELETE");rewardNotice("Group removed. Its rewards keep their current availability and return to manual control.");await loadManagedRewards()}catch(e){rewardNotice(e.message,true)}finally{remove.disabled=false}
  };details.append(remove);list.append(details);
 }
 document.getElementById("new-reward-group").replaceChildren(rewardGroupEditor({},rewards));
}
