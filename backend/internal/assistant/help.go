package assistant

import "sort"

// article is one help topic, in English and Swahili. Facts that change, like
// fees and limits, aren't written here: the fees and limits tools read them
// live. These say how things work.
type article struct{ en, sw string }

var help = map[string]article{
	"pin_and_phone": {
		en: "You sign in to BOT with a 4-digit PIN on a trusted phone. The first time on a phone, BOT checks your name, account number and phone number, and sends an SMS code. A phone stops being trusted after 5 wrong PINs, 90 days without use, signing out, or 'Forget this phone' in Profile; then BOT checks your details again. To change your PIN: Profile, PIN and phones. Kilele Bank never asks for your PIN, password or SMS code, in the chat or on the phone.",
		sw: "Unaingia BOT kwa PIN ya tarakimu 4 kwenye simu inayoaminika. Mara ya kwanza kwenye simu, BOT inathibitisha jina lako, namba ya akaunti na namba ya simu, kisha inatuma msimbo kwa SMS. Simu inaacha kuaminika baada ya PIN isiyo sahihi mara 5, siku 90 bila kutumika, kutoka, au 'Sahau simu hii' kwenye Wasifu; kisha BOT inathibitisha taarifa zako tena. Kubadilisha PIN: Wasifu, PIN na simu. Kilele Bank haitakuuliza PIN, nenosiri au msimbo wa SMS, kwenye mazungumzo wala kwa simu.",
	},
	"fingerprint": {
		en: "Fingerprint sign-in is turned on in Profile, Security, one phone at a time. With it on, your fingerprint signs you in and confirms payments instead of the PIN. If the phone's fingerprints change, BOT asks for the PIN again.",
		sw: "Kuingia kwa alama ya kidole kunawashwa kwenye Wasifu, Usalama, simu moja kwa wakati. Kikiwashwa, alama ya kidole inakuingiza na kuthibitisha malipo badala ya PIN. Alama za vidole za simu zikibadilika, BOT itaomba PIN tena.",
	},
	"limits": {
		en: "Every account has a daily limit per channel: transfers, bills, TIPS, cash and card. You can lower or raise each one up to the most the bank allows, in Pay, Limits; raising one asks for your PIN. A payment over what is left of today's limit is refused, and the limit starts again at midnight.",
		sw: "Kila akaunti ina kikomo cha kila siku kwa kila njia: uhamisho, bili, TIPS, fedha taslimu na kadi. Unaweza kupunguza au kuongeza kila kimoja hadi kiwango cha juu cha benki, kwenye Lipa, Vikomo; kuongeza kunahitaji PIN. Malipo yanayozidi kilichobaki cha kikomo cha leo yanakataliwa, na kikomo kinaanza upya saa sita usiku.",
	},
	"card_declined": {
		en: "A card payment is declined for one of these reasons: the card is frozen (unfreeze it in Cards); online payments, tap to pay or use abroad is switched off (switch it on in Cards); a wrong PIN or CVV; the PIN is blocked after 3 wrong tries; not enough money; the daily card limit is reached; the card has expired or been cancelled; or the bank's risk check stopped it. The card tool shows each declined payment and its reason.",
		sw: "Malipo ya kadi yanakataliwa kwa moja ya sababu hizi: kadi imezuiwa (ifungue kwenye Kadi); malipo ya mtandaoni, kugusa kulipa au matumizi nje ya nchi yamezimwa (yawashe kwenye Kadi); PIN au CVV si sahihi; PIN imefungwa baada ya majaribio 3; pesa hazitoshi; kikomo cha kadi cha leo kimefikiwa; kadi imeisha muda au imefutwa; au ukaguzi wa hatari wa benki umeyazuia. Zana ya kadi inaonyesha kila malipo yaliyokataliwa na sababu yake.",
	},
	"cards": {
		en: "A virtual card is free and pays online from the moment you get it. A physical card costs a fee, is collected at your branch about 2 days after ordering, and is activated in the app with its last 4 digits and a new card PIN. In Cards you can show the card's details, freeze it, switch online, tap to pay and abroad on or off, replace it with a new number, or cancel it. A payment is first held, and settles when the shop completes it; a hold the shop never completes is released after 7 days.",
		sw: "Kadi pepe ni bure na inalipa mtandaoni tangu unapoipata. Kadi ya plastiki ina ada, inachukuliwa tawini kwako takriban siku 2 baada ya kuagiza, na inawashwa kwenye programu kwa tarakimu 4 za mwisho na PIN mpya ya kadi. Kwenye Kadi unaweza kuonyesha taarifa za kadi, kuizuia, kuwasha au kuzima mtandaoni, kugusa kulipa na nje ya nchi, kuibadilisha kwa namba mpya, au kuifuta. Malipo yanashikiliwa kwanza, na yanakamilika duka linapoyakamilisha; yasipokamilishwa yanaachiliwa baada ya siku 7.",
	},
	"cardless_withdrawal": {
		en: "Withdraw cash without a card: in Pay, Withdraw, choose the amount and confirm with your PIN. BOT gives you a code that works once, for 30 minutes, at a Kilele Bank agent or ATM. The money is held until the code is used; if it expires or you cancel it, the money comes back. The cash fee is shown before you confirm.",
		sw: "Toa pesa bila kadi: kwenye Lipa, Toa pesa, chagua kiasi na uthibitishe kwa PIN. BOT inakupa msimbo unaofanya kazi mara moja, kwa dakika 30, kwa wakala au ATM ya Kilele Bank. Pesa zinashikiliwa hadi msimbo utumike; ukiisha muda au ukiufuta, pesa zinarudi. Ada ya fedha taslimu inaonyeshwa kabla ya kuthibitisha.",
	},
	"gepg": {
		en: "GePG is the government's payment gateway. In Pay, Government (GePG), type the control number from your bill: BOT shows who is billed and how much, and you confirm with your PIN. The receipt is in Payments.",
		sw: "GePG ni lango la malipo ya serikali. Kwenye Lipa, Serikali (GePG), andika namba ya kumbukumbu (control number) ya bili yako: BOT inaonyesha anayelipishwa na kiasi, nawe unathibitisha kwa PIN. Risiti iko kwenye Malipo.",
	},
	"tips": {
		en: "TIPS sends money at once to an account at another bank or to a mobile wallet (M-Pesa, Tigo Pesa, Airtel Money and others). In Pay, Other banks or Phone wallet, choose the bank or wallet and the number: BOT shows the name it belongs to before you confirm. The TIPS fee is shown first.",
		sw: "TIPS inatuma pesa papo hapo kwa akaunti ya benki nyingine au pochi ya simu (M-Pesa, Tigo Pesa, Airtel Money na nyingine). Kwenye Lipa, Benki nyingine au Pochi ya simu, chagua benki au pochi na namba: BOT inaonyesha jina la mwenye namba kabla ya kuthibitisha. Ada ya TIPS inaonyeshwa kwanza.",
	},
	"standing_orders": {
		en: "A standing order repeats a transfer or bill payment weekly or monthly, from a start date until an end date or until you stop it. If one fails, for example for lack of money, BOT tells you and tries again on the next date. You can pause, resume or cancel one in Pay, Standing orders.",
		sw: "Agizo la kudumu linarudia uhamisho au malipo ya bili kila wiki au kila mwezi, kuanzia tarehe ya kuanza hadi tarehe ya mwisho au hadi ulisimamishe. Likishindwa, kwa mfano kwa kukosa pesa, BOT inakujulisha na inajaribu tena tarehe inayofuata. Unaweza kulisimamisha kwa muda, kuliendeleza au kulifuta kwenye Lipa, Maagizo ya kudumu.",
	},
	"loans": {
		en: "Each loan instalment is collected automatically from the repayment account on its due date. You can also pay early, or pay the loan off, in Loans. If an instalment is missed, the loan is overdue: after a few grace days a penalty is charged, and the loan's classification changes the longer it stays unpaid. Paying the overdue amount brings it back to current.",
		sw: "Kila rejesho la mkopo linakatwa moja kwa moja kutoka akaunti ya marejesho siku yake ya kulipa. Unaweza pia kulipa mapema, au kumaliza mkopo, kwenye Mikopo. Rejesho likikosekana, mkopo unachelewa: baada ya siku chache za neema adhabu inatozwa, na hali ya mkopo inabadilika kadiri unavyokaa bila kulipwa. Kulipa kiasi kilichochelewa kunaurudisha kwenye hali ya kawaida.",
	},
	"fees": {
		en: "Fees depend on the account's product: a transfer fee, bill fee, TIPS fee and cash withdrawal fee each time, a card fee for a physical card, and a minimum balance the account must keep. Interest on savings is paid monthly, with tax withheld. Every fee is shown before you confirm a payment. The fees tool has today's figures.",
		sw: "Ada zinategemea aina ya akaunti: ada ya uhamisho, ya bili, ya TIPS na ya kutoa pesa kila mara, ada ya kadi ya plastiki, na salio la chini ambalo akaunti lazima ibaki nalo. Riba ya akiba inalipwa kila mwezi, kodi ikikatwa. Kila ada inaonyeshwa kabla ya kuthibitisha malipo. Zana ya ada ina viwango vya leo.",
	},
	"talk_to_person": {
		en: "To talk to a person at Kilele Bank, tap Person at the top of this chat. Your chat goes to the support team, and their answer comes here, usually within a working day. For a lost card, freeze it in Cards first: it takes one tap.",
		sw: "Kuzungumza na mtu wa Kilele Bank, gusa Mtu juu ya mazungumzo haya. Mazungumzo yako yanaenda kwa timu ya huduma, na jibu lao linakuja hapa, kwa kawaida ndani ya siku moja ya kazi. Kwa kadi iliyopotea, izuie kwanza kwenye Kadi: ni mguso mmoja.",
	},
}

func helpTopics() []string {
	topics := make([]string, 0, len(help))
	for k := range help {
		topics = append(topics, k)
	}
	sort.Strings(topics)
	return topics
}
