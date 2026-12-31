// Copyright 2026 The PictureMagic authors
//
// Licensed under the ImageMagick License (the "License"); you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	https://imagemagick.org/license/
//
// Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the specific
// language governing permissions and limitations under the License.

package draw

// These are the names of the letters with the codes from 32 to 255. The second part of a word is the width of the letter in units of
// 1/1000 of the size. The third part is the number in Unicode, if the name does not tell it.

const latin1Names = `
space exclam quotedbl numbersign dollar percent ampersand quoteright parenleft parenright asterisk plus comma minus
period slash zero one two three four five six seven eight nine colon semicolon less equal greater question at A B C D E
F G H I J K L M N O P Q R S T U V W X Y Z bracketleft backslash bracketright asciicircum underscore quoteleft a b c d e
f g h i j k l m n o p q r s t u v w x y z braceleft bar braceright asciitilde .notdef .notdef .notdef .notdef .notdef
.notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef dotlessi grave acute
circumflex tilde macron breve dotaccent dieresis .notdef ring cedilla .notdef hungarumlaut ogonek caron space exclamdown
cent sterling currency yen brokenbar section dieresis copyright ordfeminine guillemotleft logicalnot hyphen registered
macron degree plusminus twosuperior threesuperior acute mu paragraph periodcentered cedilla onesuperior ordmasculine
guillemotright onequarter onehalf threequarters questiondown Agrave Aacute Acircumflex Atilde Adieresis Aring AE
Ccedilla Egrave Eacute Ecircumflex Edieresis Igrave Iacute Icircumflex Idieresis Eth Ntilde Ograve Oacute Ocircumflex
Otilde Odieresis multiply Oslash Ugrave Uacute Ucircumflex Udieresis Yacute Thorn germandbls agrave aacute acircumflex
atilde adieresis aring ae ccedilla egrave eacute ecircumflex edieresis igrave iacute icircumflex idieresis eth ntilde
ograve oacute ocircumflex otilde odieresis divide oslash ugrave uacute ucircumflex udieresis yacute thorn ydieresis`

const symbolNames = `
space:250 exclam:333 universal:713 numbersign:500 existential:549 percent:833 ampersand:778 suchthat:439 parenleft:333
parenright:333 asteriskmath:500 plus:549 comma:250 minus:549 period:250 slash:278 zero:500 one:500 two:500 three:500
four:500 five:500 six:500 seven:500 eight:500 nine:500 colon:278 semicolon:278 less:549 equal:549 greater:549
question:444 congruent:549 Alpha:722 Beta:667 Chi:722 Delta:612 Epsilon:611 Phi:763 Gamma:603 Eta:722 Iota:333
theta1:631 Kappa:722 Lambda:686 Mu:889 Nu:722 Omicron:722 Pi:768 Theta:741 Rho:556 Sigma:592 Tau:611 Upsilon:690
sigma1:439 Omega:768 Xi:645 Psi:795 Zeta:611 bracketleft:333 therefore:863 bracketright:333 perpendicular:658
underscore:500 radicalex:500 alpha:631 beta:549 chi:549 delta:494 epsilon:439 phi:521 gamma:411 eta:603 iota:329
phi1:603 kappa:549 lambda:549 mu:576 nu:521 omicron:549 pi:549 theta:521 rho:549 sigma:603 tau:439 upsilon:576
omega1:713 omega:686 xi:493 psi:686 zeta:494 braceleft:480 bar:200 braceright:480 similar:549 .notdef apple:790 .notdef
.notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef
.notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef
Euro:750 Upsilon1:620 minute:247 lessequal:549 fraction:167 infinity:713 florin:500 club:753 diamond:753 heart:753
spade:753 arrowboth:1042 arrowleft:987 arrowup:603 arrowright:987 arrowdown:603 degree:400 plusminus:549 second:411
greaterequal:549 multiply:549 proportional:713 partialdiff:494 bullet:460 divide:549 notequal:549 equivalence:549
approxequal:549 ellipsis:1000 arrowvertex:603 arrowhorizex:1000 carriagereturn:658 aleph:823 Ifraktur:686 Rfraktur:795
weierstrass:987 circlemultiply:768 circleplus:768 emptyset:823 intersection:768 union:768 propersuperset:713
reflexsuperset:713 notsubset:713 propersubset:713 reflexsubset:713 element:713 notelement:713 angle:768 gradient:713
registerserif:790 copyrightserif:790 trademarkserif:890 product:823 radical:549 dotmath:250 logicalnot:713
logicaland:603 logicalor:603 arrowdblboth:1042 arrowdblleft:987 arrowdblup:603 arrowdblright:987 arrowdbldown:603
lozenge:494 angleleft:329 registersans:790 copyrightsans:790 trademarksans:786 summation:713 parenlefttp:384
parenleftex:384 parenleftbt:384 bracketlefttp:384 bracketleftex:384 bracketleftbt:384 bracelefttp:494 braceleftmid:494
braceleftbt:494 braceex:494 .notdef angleright:329 integral:274 integraltp:686 integralex:686 integralbt:686
parenrighttp:384 parenrightex:384 parenrightbt:384 bracketrighttp:384 bracketrightex:384 bracketrightbt:384
bracerighttp:494 bracerightmid:494 bracerightbt:494 .notdef`

const dingbatNames = `
space:278:20 a1:974:2701 a2:961:2702 a202:974:2703 a3:980:2704 a4:719:260e a5:789:2706 a119:790:2707 a118:791:2708
a117:690:2709 a11:960:261b a12:939:261e a13:549:270c a14:855:270d a15:911:270e a16:933:270f a105:911:2710 a17:945:2711
a18:974:2712 a19:755:2713 a20:846:2714 a21:762:2715 a22:761:2716 a23:571:2717 a24:677:2718 a25:763:2719 a26:760:271a
a27:759:271b a28:754:271c a6:494:271d a7:552:271e a8:537:271f a9:577:2720 a10:692:2721 a29:786:2722 a30:788:2723
a31:788:2724 a32:790:2725 a33:793:2726 a34:794:2727 a35:816:2605 a36:823:2729 a37:789:272a a38:841:272b a39:823:272c
a40:833:272d a41:816:272e a42:831:272f a43:923:2730 a44:744:2731 a45:723:2732 a46:749:2733 a47:790:2734 a48:792:2735
a49:695:2736 a50:776:2737 a51:768:2738 a52:792:2739 a53:759:273a a54:707:273b a55:708:273c a56:682:273d a57:701:273e
a58:826:273f a59:815:2740 a60:789:2741 a61:789:2742 a62:707:2743 a63:687:2744 a64:696:2745 a65:689:2746 a66:786:2747
a67:787:2748 a68:713:2749 a69:791:274a a70:785:274b a71:791:25cf a72:873:274d a73:761:25a0 a74:762:274f a203:762:2750
a75:759:2751 a204:759:2752 a76:892:25b2 a77:892:25bc a78:788:25c6 a79:784:2756 a81:438:25d7 a82:138:2758 a83:277:2759
a84:415:275a a97:392:275b a98:392:275c a99:668:275d a100:668:275e .notdef a89 a90 a93 a94 a91 a92 a205 a85 a206 a86 a87
a88 a95 a96 .notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef .notdef
.notdef .notdef .notdef .notdef .notdef .notdef a101:732:2761 a102:544:2762 a103:544:2763 a104:910:2764 a106:667:2765
a107:760:2766 a108:760:2767 a112:776:2663 a111:595:2666 a110:694:2665 a109:626:2660 a120:788:2460 a121:788:2461
a122:788:2462 a123:788:2463 a124:788:2464 a125:788:2465 a126:788:2466 a127:788:2467 a128:788:2468 a129:788:2469
a130:788:2776 a131:788:2777 a132:788:2778 a133:788:2779 a134:788:277a a135:788:277b a136:788:277c a137:788:277d
a138:788:277e a139:788:277f a140:788:2780 a141:788:2781 a142:788:2782 a143:788:2783 a144:788:2784 a145:788:2785
a146:788:2786 a147:788:2787 a148:788:2788 a149:788:2789 a150:788:278a a151:788:278b a152:788:278c a153:788:278d
a154:788:278e a155:788:278f a156:788:2790 a157:788:2791 a158:788:2792 a159:788:2793 a160:894:2794 a161:838:2192
a163:1016:2194 a164:458:2195 a196:748:2798 a165:924:2799 a192:748:279a a166:918:279b a167:927:279c a168:928:279d
a169:928:279e a170:834:279f a171:873:27a0 a172:828:27a1 a173:924:27a2 a162:924:27a3 a174:917:27a4 a175:930:27a5
a176:931:27a6 a177:463:27a7 a178:883:27a8 a179:836:27a9 a193:836:27aa a180:867:27ab a199:867:27ac a181:696:27ad
a200:696:27ae a182:874:27af .notdef a201:874:27b1 a183:760:27b2 a184:946:27b3 a197:771:27b4 a185:865:27b5 a194:771:27b6
a198:888:27b7 a186:967:27b8 a195:888:27b9 a187:831:27ba a188:873:27bb a189:927:27bc a190:970:27bd a191:918:27be .notdef`
