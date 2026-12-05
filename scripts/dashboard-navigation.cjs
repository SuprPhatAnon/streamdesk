const routes = {
 overview:['Overview'],alerts:['Alerts','Default alerts'],'subscription-settings':['Alerts','Subscriptions'],'bits-settings':['Alerts','Bits'],'layout-settings':['Alerts','Layout & sound'],'emote-settings':['Alerts','Emotes'],'media-settings':['Media'],commands:['Chat','Commands'],'first-chats':['Chat','First-chat greetings'],'garden-settings':['Chat','Chat garden'],'reward-alerts':['Rewards','Reward alerts'],'reward-management':['Rewards','Manage rewards'],connection:['Connection']
};
async function show(page, route) {
 const [group,tab]=routes[route];
 await page.locator('#dashboard-navigation').getByRole('link',{name:group,exact:true}).click();
 if(tab)await page.getByRole('tab',{name:tab,exact:true}).click();
 await page.locator('#'+route).waitFor({state:'visible'});
}
module.exports={show,routes};
